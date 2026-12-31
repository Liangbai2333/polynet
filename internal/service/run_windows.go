package service

import (
	"context"
	"errors"
	"sync"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
)

// Run calls daemon, which runs until ctx is done, and returns what it returns.
//
// If Windows has started this process as the service, Run says that the service is
// running as soon as daemon calls ready, and ends ctx when it is to stop or the
// computer shuts down. In any other process, ready means nothing.
func Run(ctx context.Context, daemon func(ctx context.Context, ready func()) error) error {
	isService, err := svc.IsWindowsService()
	if err != nil {
		return err
	}
	if !isService {
		return daemon(ctx, func() {})
	}
	// Libraries come from the folder of the program and from Windows, never from
	// PATH, which can have folders that other users can write to.
	if err := windows.SetDefaultDllDirectories(windows.LOAD_LIBRARY_SEARCH_APPLICATION_DIR | windows.LOAD_LIBRARY_SEARCH_SYSTEM32); err != nil {
		return err
	}
	// Windows tells the programs in a terminal when a user logs off, and Go takes
	// that for SIGTERM. The service goes on.
	procFreeConsole.Call()

	h := &handler{ctx: ctx, daemon: daemon, toStart: toStart}
	return errors.Join(svc.Run(serviceName, h), h.err)
}

// toStart reports whether the service is to run now that Windows has started it.
// It is not if a command has stopped it, and Windows only starts it again because
// its process was gone before; see stoppedKey.
func toStart() bool {
	reason, err := svc.DynamicStartReason()
	if err == nil && reason&svc.StartReasonRestartOnFailure != 0 && keyExists(serviceKey+`\`+stoppedKey) {
		return false
	}
	markStopped(registry.LOCAL_MACHINE, serviceKey, false)
	return true
}

// handler is the service for Windows.
type handler struct {
	ctx     context.Context
	daemon  func(ctx context.Context, ready func()) error
	toStart func() bool
	err     error // of daemon
}

// startHint is how long Windows is to wait for the next sign of life while the
// service starts or stops, and hintInterval how often there is one.
const (
	startHint    = 10 * time.Second
	hintInterval = 2 * time.Second
)

// Execute returns the exit code. Windows starts the service again if that is not
// 0, so it has to be 0 whenever the service was told to stop.
func (h *handler) Execute(_ []string, requests <-chan svc.ChangeRequest, status chan<- svc.Status) (specific bool, exitCode uint32) {
	if !h.toStart() {
		return false, 0
	}
	ctx, stop := context.WithCancel(h.ctx)
	defer stop()
	now := svc.Status{State: svc.StartPending, WaitHint: uint32(startHint.Milliseconds())}
	status <- now

	ready := make(chan struct{})
	done := make(chan error, 1)
	go func() { done <- h.daemon(ctx, sync.OnceFunc(func() { close(ready) })) }()
	ticks := time.NewTicker(hintInterval)
	defer ticks.Stop()
	stopping := false
	for {
		select {
		case <-ready:
			ready = nil
			if !stopping {
				now = svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptPreShutdown}
				status <- now
			}
		case <-ticks.C:
			if now.State != svc.Running {
				now.CheckPoint++
				status <- now
			}
		case r := <-requests:
			switch r.Cmd {
			case svc.Interrogate:
				status <- now
			case svc.Stop, svc.PreShutdown:
				stopping = true
				now = svc.Status{State: svc.StopPending, WaitHint: uint32(startHint.Milliseconds())}
				status <- now
				stop()
			}
		case h.err = <-done:
			if stopping {
				return false, 0
			}
			return true, 1
		}
	}
}
