//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/jiind/opcda-access-adapter/internal/app"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/eventlog"
	"golang.org/x/sys/windows/svc/mgr"
)

const (
	windowsServiceAccount = `NT AUTHORITY\LocalService`
	serviceStateTimeout   = 30 * time.Second
)

const (
	serviceStartupConfigFailed uint32 = iota + 1
	serviceStartupInitFailed
	serviceStartupListenerFailed
)

type windowsServiceFiles struct {
	name          string
	configPath    string
	executable    string
	frontend      app.FrontendType
	listenAddress string
}

func installAndStartWindowsService(options serviceInstallOptions) (serviceInstallResult, error) {
	resolved, err := resolveServiceFiles(options)
	if err != nil {
		return serviceInstallResult{}, err
	}
	manager, err := mgr.Connect()
	if err != nil {
		return serviceInstallResult{}, fmt.Errorf("connect to local Service Control Manager (Administrator required): %w", err)
	}
	defer manager.Disconnect()

	if existing, openErr := manager.OpenService(resolved.name); openErr == nil {
		_ = existing.Close()
		return serviceInstallResult{}, fmt.Errorf("Windows Service %q already exists; setup never replaces an existing service", resolved.name)
	} else if !errors.Is(openErr, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return serviceInstallResult{}, fmt.Errorf("check existing Windows Service: %w", openErr)
	}

	service, err := manager.CreateService(
		resolved.name,
		resolved.executable,
		mgr.Config{
			StartType:        mgr.StartAutomatic,
			ErrorControl:     mgr.ErrorNormal,
			ServiceStartName: windowsServiceAccount,
			DisplayName:      "OPC DA Access Adapter (" + resolved.name + ")",
			Description:      "Access to one explicitly configured local OPC DA server",
		},
		"service", "run", "--name", resolved.name, "--config", resolved.configPath,
	)
	if err != nil {
		return serviceInstallResult{}, fmt.Errorf("create Windows Service: %w", err)
	}
	defer service.Close()
	if err := eventlog.InstallAsEventCreate(resolved.name, eventlog.Error|eventlog.Warning|eventlog.Info); err != nil {
		deleteErr := service.Delete()
		return serviceInstallResult{}, errors.Join(fmt.Errorf("install Windows Event Log source: %w", err), wrapCleanup("delete service after Event Log setup failure", deleteErr))
	}
	result := serviceInstallResult{frontend: resolved.frontend, automaticPort: usesAutomaticListenPort(resolved.listenAddress)}
	var checkpoint uint64
	var haveCheckpoint bool
	if result.automaticPort {
		checkpoint, haveCheckpoint = serviceListenerCheckpoint(resolved.name)
	}
	if err := service.Start(); err != nil {
		deleteErr := service.Delete()
		eventErr := eventlog.Remove(resolved.name)
		return serviceInstallResult{}, errors.Join(
			fmt.Errorf("start Windows Service: %w", err),
			wrapCleanup("delete service after start failure", deleteErr),
			wrapCleanup("remove Event Log source after start failure", eventErr),
		)
	}
	status, err := waitForServiceState(service, svc.Running, serviceStateTimeout)
	if err != nil {
		cleanupErr := stopAndDeleteService(service)
		eventErr := eventlog.Remove(resolved.name)
		return serviceInstallResult{}, errors.Join(serviceStartupError(status, resolved, err), cleanupErr, wrapCleanup("remove Event Log source after startup failure", eventErr))
	}
	if haveCheckpoint && status.ProcessId != 0 {
		address := waitForServiceListenerAddress(resolved.name, resolved.frontend, checkpoint)
		if address != "" {
			current, err := service.Query()
			if err == nil && current.State == svc.Running && current.ProcessId == status.ProcessId {
				result.assignedAddress = address
			}
		}
	}
	return result, nil
}

func uninstallWindowsService(name string) error {
	manager, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect to local Service Control Manager (Administrator required): %w", err)
	}
	defer manager.Disconnect()
	service, err := manager.OpenService(name)
	if err != nil {
		return fmt.Errorf("open Windows Service %q: %w", name, err)
	}
	defer service.Close()
	serviceErr := stopAndDeleteService(service)
	if serviceErr != nil {
		return serviceErr
	}
	if err := eventlog.Remove(name); err != nil {
		return fmt.Errorf("remove Windows Event Log source: %w", err)
	}
	return nil
}

func stopAndDeleteService(service *mgr.Service) error {
	status, err := service.Query()
	if err != nil {
		return fmt.Errorf("query Windows Service before removal: %w", err)
	}
	var stopErr error
	if status.State != svc.Stopped {
		if _, err := service.Control(svc.Stop); err != nil && !errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
			stopErr = fmt.Errorf("request Windows Service stop: %w", err)
		} else if _, err := waitForServiceState(service, svc.Stopped, serviceStateTimeout); err != nil {
			stopErr = fmt.Errorf("wait for Windows Service stop: %w", err)
		}
	}
	if stopErr != nil {
		return stopErr
	}
	if err := service.Delete(); err != nil {
		return fmt.Errorf("delete Windows Service: %w", err)
	}
	return nil
}

func waitForServiceState(service *mgr.Service, wanted svc.State, timeout time.Duration) (svc.Status, error) {
	deadline := time.Now().Add(timeout)
	for {
		status, err := service.Query()
		if err != nil {
			return svc.Status{}, err
		}
		if status.State == wanted {
			return status, nil
		}
		if wanted == svc.Running && status.State == svc.Stopped {
			return status, fmt.Errorf("service stopped during startup (win32=%d service=%d)", status.Win32ExitCode, status.ServiceSpecificExitCode)
		}
		if time.Now().After(deadline) {
			return status, fmt.Errorf("timed out in state %d waiting for %d", status.State, wanted)
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func serviceStartupError(status svc.Status, files windowsServiceFiles, cause error) error {
	if status.State == svc.Stopped {
		code := syscall.Errno(status.Win32ExitCode)
		switch code {
		case windows.ERROR_SERVICE_SPECIFIC_ERROR:
			switch status.ServiceSpecificExitCode {
			case serviceStartupConfigFailed:
				cause = fmt.Errorf("could not load service configuration %q as LocalService: %w", files.configPath, cause)
			case serviceStartupInitFailed:
				cause = fmt.Errorf("could not initialize the %s adapter: %w", files.frontend, cause)
			case serviceStartupListenerFailed:
				cause = fmt.Errorf("could not start the %s TCP listener at %s: %w", files.frontend, files.listenAddress, cause)
			}
		case windows.WSAEACCES, windows.WSAEADDRINUSE, windows.WSAEADDRNOTAVAIL:
			cause = fmt.Errorf("could not bind the %s TCP listener at %s (%v): %w", files.frontend, files.listenAddress, code, cause)
		case windows.NO_ERROR:
		default:
			cause = fmt.Errorf("%v: %w", code, cause)
		}
	}
	return fmt.Errorf("wait for Windows Service startup: %w\nCheck the Windows Application Event Log (source %s).", cause, files.name)
}

func resolveServiceFiles(options serviceInstallOptions) (windowsServiceFiles, error) {
	if !serviceNamePattern.MatchString(options.Name) {
		return windowsServiceFiles{}, fmt.Errorf("invalid Windows Service name")
	}
	configPath, err := filepath.Abs(options.ConfigPath)
	if err != nil {
		return windowsServiceFiles{}, fmt.Errorf("resolve configuration path: %w", err)
	}
	config, err := app.LoadConfigFile(configPath)
	if err != nil {
		return windowsServiceFiles{}, fmt.Errorf("validate service configuration: %w", err)
	}
	if config.Frontend == app.FrontendMCP {
		return windowsServiceFiles{}, fmt.Errorf("MCP stdio must be launched by an MCP client and cannot be installed as a Windows Service")
	}
	configInfo, err := os.Stat(configPath)
	if err != nil {
		return windowsServiceFiles{}, fmt.Errorf("inspect service configuration: %w", err)
	}
	if !configInfo.Mode().IsRegular() {
		return windowsServiceFiles{}, fmt.Errorf("service configuration must be a regular file")
	}
	executable, err := os.Executable()
	if err != nil {
		return windowsServiceFiles{}, fmt.Errorf("locate adapter executable: %w", err)
	}
	executable, err = filepath.Abs(executable)
	if err != nil {
		return windowsServiceFiles{}, fmt.Errorf("resolve adapter executable: %w", err)
	}
	return windowsServiceFiles{
		name:          options.Name,
		configPath:    configPath,
		executable:    executable,
		frontend:      config.Frontend,
		listenAddress: config.ListenAddress(),
	}, nil
}

func runWindowsServiceDispatcher(options serviceInstallOptions) error {
	if !serviceNamePattern.MatchString(options.Name) {
		return fmt.Errorf("invalid Windows Service name")
	}
	configPath, err := filepath.Abs(options.ConfigPath)
	if err != nil {
		return fmt.Errorf("resolve service configuration: %w", err)
	}
	return svc.Run(options.Name, &adapterServiceHandler{serviceName: options.Name, configPath: configPath})
}

type adapterServiceHandler struct {
	serviceName string
	configPath  string
}

func (handler *adapterServiceHandler) Execute(_ []string, requests <-chan svc.ChangeRequest, statuses chan<- svc.Status) (bool, uint32) {
	events := windowsServiceEventLog{source: handler.serviceName}
	defer events.close()
	statuses <- svc.Status{State: svc.StartPending, WaitHint: 15000}
	config, err := app.LoadConfigFile(handler.configPath)
	if err != nil {
		slog.Error("load service configuration", "error", err)
		events.write(slog.LevelError, "load service configuration: "+err.Error())
		return true, serviceStartupConfigFailed
	}
	service, err := app.New(withBuildInfo(config), nil)
	if err != nil {
		slog.Error("create adapter service", "error", err)
		events.write(slog.LevelError, "create adapter: "+err.Error())
		return true, serviceStartupInitFailed
	}
	if err := service.Start(); err != nil {
		slog.Error("start adapter service", "error", err)
		events.write(slog.LevelError, "start adapter: "+err.Error())
		return listenerStartupExitCode(err)
	}
	current := svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	statuses <- current
	slog.Info("adapter Windows Service listener started", "frontend", service.Frontend(), "address", service.Address())
	pending := serviceStartupEvents{
		listener: serviceListenerMessagePrefix(service.Frontend()) + service.Address(),
	}

	ticker := time.NewTicker(sourceStatusInterval)
	defer ticker.Stop()
	var reporter sourceStatusReporter
	exitCode := uint32(0)
	running := true
	for running {
		if level, message := reporter.update(service.RuntimeStatus()); message != "" {
			slog.Log(context.Background(), level, message)
			pending.source = message
			pending.sourceLevel = level
		}
		pending.flush(events.write)
		select {
		case <-ticker.C:
		case request, ok := <-requests:
			if !ok {
				running = false
				continue
			}
			switch request.Cmd {
			case svc.Interrogate:
				statuses <- current
			case svc.Stop, svc.Shutdown:
				running = false
			}
		case err := <-service.Errors():
			slog.Error("adapter listener failed", "frontend", service.Frontend(), "error", err)
			events.write(slog.LevelError, fmt.Sprintf("%s listener failed: %v", service.Frontend(), err))
			exitCode = 1
			running = false
		}
	}

	statuses <- svc.Status{State: svc.StopPending, WaitHint: 15000}
	shutdownContext, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := service.Shutdown(shutdownContext); err != nil && !errors.Is(err, context.Canceled) {
		slog.Error("shutdown adapter Windows Service", "error", err)
		events.write(slog.LevelError, "adapter shutdown failed: "+err.Error())
		exitCode = 1
	}
	if exitCode == 0 {
		events.write(slog.LevelInfo, "OPC DA Access Adapter stopped")
	}
	return false, exitCode
}

func listenerStartupExitCode(err error) (serviceSpecific bool, code uint32) {
	// Take the system code from the socket operation. Start may join the
	// listen error with a separate DA cleanup error.
	var listenErr *net.OpError
	var nativeCode syscall.Errno
	if errors.As(err, &listenErr) && listenErr.Op == "listen" && errors.As(listenErr.Err, &nativeCode) && nativeCode != 0 {
		return false, uint32(nativeCode)
	}
	return true, serviceStartupListenerFailed
}

// windowsServiceEventLog reopens the classic event source if Windows returns
// a write error. Installation and source registration can become visible at
// different times, so the service retries pending startup records while running.
type windowsServiceEventLog struct {
	source    string
	handle    *eventlog.Log
	lastError string
}

func (log *windowsServiceEventLog) close() {
	if log.handle != nil {
		_ = log.handle.Close()
		log.handle = nil
	}
}

func (log *windowsServiceEventLog) write(level slog.Level, message string) bool {
	if log.handle == nil {
		handle, err := eventlog.Open(log.source)
		if err != nil {
			log.reportError(err)
			return false
		}
		log.handle = handle
	}
	var err error
	switch level {
	case slog.LevelError:
		err = log.handle.Error(2, message)
	case slog.LevelWarn:
		err = log.handle.Warning(3, message)
	default:
		err = log.handle.Info(1, message)
	}
	if err != nil {
		log.close()
		log.reportError(err)
		return false
	}
	log.lastError = ""
	return true
}

func (log *windowsServiceEventLog) reportError(err error) {
	if message := err.Error(); message != log.lastError {
		slog.Warn("could not write Windows Event Log", "error", err)
		log.lastError = message
	}
}

func wrapCleanup(operation string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", operation, err)
}
