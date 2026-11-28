//go:build windows

package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/jiind/opcda-access-adapter/internal/app"
	"github.com/jiind/opcda-access-adapter/internal/opcda"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
)

// TestMCPServiceRejectedBeforeSCM는 stdio 설정으로 서비스 설치를 시작하지 않게 한다.
func TestMCPServiceRejectedBeforeSCM(t *testing.T) {
	// 1. 유효한 MCP 설정 파일을 준비한다.
	config := app.DefaultConfig()
	config.Frontend = app.FrontendMCP
	config.Source.CLSID = "{AAAAAAAA-AAAA-AAAA-AAAA-AAAAAAAAAAAA}"
	path := filepath.Join(t.TempDir(), "mcp.json")
	if err := app.WriteConfigFileExclusive(path, config); err != nil {
		t.Fatal(err)
	}

	// 2. 관리자 권한이나 SCM 연결을 사용하기 전에 거부한다.
	if _, err := resolveServiceFiles(serviceInstallOptions{Name: "OPCDA_Test", ConfigPath: path}); err == nil {
		t.Fatal("MCP stdio accepted as a Windows Service")
	}
}

func TestResolveServiceFilesUsesAbsoluteValidatedPaths(t *testing.T) {
	config, err := app.GuidedSetupConfig(
		opcda.SourceConfig{CLSID: "{AAAAAAAA-AAAA-AAAA-AAAA-AAAAAAAAAAAA}"},
		"127.0.0.1:18080",
		false,
	)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "adapter.json")
	if err := app.WriteConfigFileExclusive(path, config); err != nil {
		t.Fatal(err)
	}
	resolved, err := resolveServiceFiles(serviceInstallOptions{Name: "OPCDA_Test", ConfigPath: path})
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(resolved.configPath) || !filepath.IsAbs(resolved.executable) || resolved.name != "OPCDA_Test" ||
		resolved.frontend != app.FrontendHTTP || resolved.listenAddress != "127.0.0.1:18080" {
		t.Fatalf("resolved=%+v", resolved)
	}
}

func TestResolveServiceFilesRejectsInvalidNameAndConfig(t *testing.T) {
	if _, err := resolveServiceFiles(serviceInstallOptions{Name: "bad name", ConfigPath: "missing"}); err == nil {
		t.Fatal("invalid service name was accepted")
	}
	if _, err := resolveServiceFiles(serviceInstallOptions{Name: "OPCDA_Test", ConfigPath: filepath.Join(t.TempDir(), "missing")}); err == nil {
		t.Fatal("missing config was accepted")
	}
}

func TestListenerStartupExitCodeUsesSocketError(t *testing.T) {
	for _, nativeCode := range []syscall.Errno{windows.WSAEACCES, windows.WSAEADDRINUSE, windows.WSAEADDRNOTAVAIL} {
		t.Run(fmt.Sprint(uint32(nativeCode)), func(t *testing.T) {
			listenErr := &net.OpError{Op: "listen", Net: "tcp", Err: os.NewSyscallError("bind", nativeCode)}
			startupErr := errors.Join(fmt.Errorf("listen on 127.0.0.1:18080: %w", listenErr), windows.ERROR_ACCESS_DENIED)
			if specific, code := listenerStartupExitCode(startupErr); specific || code != uint32(nativeCode) {
				t.Fatalf("got serviceSpecific=%t code=%d, want Win32 code %d", specific, code, uint32(nativeCode))
			}
		})
	}
	nonNative := &net.OpError{Op: "listen", Net: "tcp", Err: errors.New("no usable address")}
	if specific, code := listenerStartupExitCode(errors.Join(nonNative, windows.ERROR_ACCESS_DENIED)); !specific || code != serviceStartupListenerFailed {
		t.Fatalf("non-native listen failure reported serviceSpecific=%t code=%d", specific, code)
	}
}

func TestServiceStartupErrorIdentifiesFailingStage(t *testing.T) {
	files := windowsServiceFiles{
		name:          "OPCDA_Test",
		configPath:    `C:\fixture\adapter.json`,
		frontend:      app.FrontendGRPC,
		listenAddress: "127.0.0.1:18080",
	}
	for _, tc := range []struct {
		name         string
		win32        syscall.Errno
		specific     uint32
		wantContains string
	}{
		{"binding", windows.WSAEADDRINUSE, 0, "could not bind the grpc TCP listener at 127.0.0.1:18080"},
		{"configuration", windows.ERROR_SERVICE_SPECIFIC_ERROR, serviceStartupConfigFailed, "as LocalService"},
		{"initialization", windows.ERROR_SERVICE_SPECIFIC_ERROR, serviceStartupInitFailed, "could not initialize the grpc adapter"},
		{"listener", windows.ERROR_SERVICE_SPECIFIC_ERROR, serviceStartupListenerFailed, "could not start the grpc TCP listener at 127.0.0.1:18080"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status := svc.Status{State: svc.Stopped, Win32ExitCode: uint32(tc.win32), ServiceSpecificExitCode: tc.specific}
			cause := fmt.Errorf("service stopped during startup (win32=%d service=%d)", uint32(tc.win32), tc.specific)
			err := serviceStartupError(status, files, cause)
			if !errors.Is(err, cause) || !strings.Contains(err.Error(), tc.wantContains) || !strings.Contains(err.Error(), "Windows Application Event Log (source OPCDA_Test)") {
				t.Fatalf("unexpected startup error %q", err)
			}
		})
	}
}

func TestServiceListenerAddressRequiresCurrentFrontendRecord(t *testing.T) {
	http := serviceListenerMessagePrefix(app.FrontendHTTP)
	grpc := serviceListenerMessagePrefix(app.FrontendGRPC)
	events := []serviceInformationEvent{
		{RecordID: 17, Data: []string{"OPC DA source connected (generation 1)"}},
		{RecordID: 16, Data: []string{http + "127.0.0.1:0"}},
		{RecordID: 15, Data: []string{http + "[::1%bad\nzone]:56000"}},
		{RecordID: 14, Data: []string{grpc + "127.0.0.1:51001"}},
		{RecordID: 12, Data: []string{http + "127.0.0.1:51000"}},
	}
	if address := serviceListenerAddress(events, app.FrontendHTTP, 12); address != "" {
		t.Fatalf("reported an address from a stale, invalid, or different frontend record %q", address)
	}
	events = append([]serviceInformationEvent{{RecordID: 18, Data: []string{http + "[::1]:51800"}}}, events...)
	if address := serviceListenerAddress(events, app.FrontendHTTP, 12); address != "[::1]:51800" {
		t.Fatalf("address=%q, want the current IPv6 listener", address)
	}
}
