//go:build windows

package main

import (
	"encoding/xml"
	"errors"
	"fmt"
	"net/netip"
	"runtime"
	"strings"
	"time"
	"unicode"
	"unsafe"

	"github.com/jiind/opcda-access-adapter/internal/app"
	"golang.org/x/sys/windows"
)

const (
	evtQueryChannelPath      = 0x1
	evtQueryReverseDirection = 0x200
	evtRenderEventXML        = 1
	serviceEventLimit        = 8
	serviceEventBufferBytes  = 32 << 10
)

var (
	wevtapiDLL = windows.NewLazySystemDLL("wevtapi.dll")
	evtQuery   = wevtapiDLL.NewProc("EvtQuery")
	evtNext    = wevtapiDLL.NewProc("EvtNext")
	evtRender  = wevtapiDLL.NewProc("EvtRender")
	evtClose   = wevtapiDLL.NewProc("EvtClose")
)

type serviceInformationEvent struct {
	RecordID uint64   `xml:"System>EventRecordID"`
	Data     []string `xml:"EventData>Data"`
}

func serviceListenerMessagePrefix(frontend app.FrontendType) string {
	return "OPC DA Access Adapter " + string(frontend) + " listener started on "
}

func serviceListenerCheckpoint(name string) (uint64, bool) {
	events, err := readServiceInformationEvents(name, 0, 1)
	if err != nil {
		return 0, false
	}
	if len(events) == 0 {
		return 0, true
	}
	return events[0].RecordID, events[0].RecordID != 0
}

func waitForServiceListenerAddress(name string, frontend app.FrontendType, checkpoint uint64) string {
	deadline := time.Now().Add(3 * time.Second)
	for {
		events, err := readServiceInformationEvents(name, checkpoint, serviceEventLimit)
		if err != nil && !errors.Is(err, windows.ERROR_TIMEOUT) {
			return ""
		}
		if address := serviceListenerAddress(events, frontend, checkpoint); address != "" {
			return address
		}
		if time.Now().After(deadline) {
			return ""
		}
		time.Sleep(150 * time.Millisecond)
	}
}

func serviceListenerAddress(events []serviceInformationEvent, frontend app.FrontendType, checkpoint uint64) string {
	prefix := serviceListenerMessagePrefix(frontend)
	for _, event := range events {
		if event.RecordID <= checkpoint || len(event.Data) == 0 {
			continue
		}
		text, found := strings.CutPrefix(event.Data[0], prefix)
		if !found || strings.ContainsFunc(text, unicode.IsControl) {
			continue
		}
		address, err := netip.ParseAddrPort(text)
		if err == nil && address.Port() != 0 {
			return address.String()
		}
	}
	return ""
}

func readServiceInformationEvents(name string, checkpoint uint64, limit int) ([]serviceInformationEvent, error) {
	if !serviceNamePattern.MatchString(name) {
		return nil, fmt.Errorf("invalid Windows Service name")
	}
	application, _ := windows.UTF16PtrFromString("Application")
	filter, _ := windows.UTF16PtrFromString(fmt.Sprintf(
		"*[System[Provider[@Name='%s'] and EventID=1 and EventRecordID > %d]]", name, checkpoint))

	// EvtQuery result handles must be read and closed on their creating thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	query, _, err := evtQuery.Call(0, uintptr(unsafe.Pointer(application)), uintptr(unsafe.Pointer(filter)),
		evtQueryChannelPath|evtQueryReverseDirection)
	if query == 0 {
		return nil, err
	}
	defer evtClose.Call(query)

	var events []serviceInformationEvent
	for range limit {
		var event uintptr
		var returned uint32
		ok, _, err := evtNext.Call(query, 1, uintptr(unsafe.Pointer(&event)), 0, 0, uintptr(unsafe.Pointer(&returned)))
		if ok == 0 {
			if errors.Is(err, windows.ERROR_NO_MORE_ITEMS) {
				break
			}
			return nil, err
		}
		if returned != 1 || event == 0 {
			if event != 0 {
				evtClose.Call(event)
			}
			return nil, fmt.Errorf("unexpected Windows Event Log result")
		}
		record, renderErr := renderServiceInformationEvent(event)
		evtClose.Call(event)
		if renderErr != nil {
			return nil, renderErr
		}
		events = append(events, record)
	}
	return events, nil
}

func renderServiceInformationEvent(event uintptr) (serviceInformationEvent, error) {
	var record serviceInformationEvent
	var used, properties uint32
	var buffer [serviceEventBufferBytes / 2]uint16
	ok, _, err := evtRender.Call(0, event, evtRenderEventXML, serviceEventBufferBytes,
		uintptr(unsafe.Pointer(&buffer[0])), uintptr(unsafe.Pointer(&used)), uintptr(unsafe.Pointer(&properties)))
	if ok == 0 {
		return record, err
	}
	if used == 0 || used > serviceEventBufferBytes || used%2 != 0 {
		return record, fmt.Errorf("invalid Windows Event Log XML size")
	}
	err = xml.Unmarshal([]byte(windows.UTF16ToString(buffer[:used/2])), &record)
	return record, err
}
