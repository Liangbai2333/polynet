package service

import (
	"errors"
	"fmt"
	"reflect"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const (
	// serviceName is the service's name for Windows.
	serviceName = "Polynet"

	serviceKey = `SYSTEM\CurrentControlSet\Services\` + serviceName

	// stoppedKey is there from the moment that a command stops the service until
	// it starts again. Windows forgets it when it shuts down.
	//
	// Windows starts the service again when its process is gone, and nothing takes
	// that back once it is due: neither other settings nor stopping the service.
	// So a daemon that Windows starts for this reason looks for the key, and ends
	// at once if it is there; see Run.
	stoppedKey = "Stopped"
)

// settings are how Windows runs the service. docs/decisions.md ADR-042 has the
// reasons.
type settings struct {
	command, account   string
	title, description string
	kind, start        uint32
	delayed            bool
	needs              []string // the services that Windows starts first

	// Windows starts the service again when it ends by itself: after the first of
	// these delays, the next time after the second one, and so on, and each time
	// after the last one then. forget is after how many seconds without that it
	// begins again with the first one. exitCodes says that an exit code other
	// than 0 counts, not only a process that is gone without a word.
	restarts  []mgr.RecoveryAction
	forget    uint32
	exitCodes bool

	shutdown uint32 // milliseconds that it may take when the computer shuts down
	access   string // the access list, in SDDL
}

func ownSettings(program string) settings {
	restart := func(delay time.Duration) mgr.RecoveryAction {
		return mgr.RecoveryAction{Type: mgr.ServiceRestart, Delay: delay}
	}
	return settings{
		// Without the quotes, Windows would first try C:\Program.exe.
		command: `"` + program + `" daemon`,
		account: "LocalSystem",
		title:   "Polynet",
		description: "Connects this computer to several Tailscale and EasyTier networks at the same time. " +
			"If this service is stopped, their devices cannot be reached.",
		kind:  windows.SERVICE_WIN32_OWN_PROCESS,
		start: mgr.StartAutomatic,
		// The Base Filtering Engine, for the filters that keep our own packets out
		// of the TUN. The daemon only tries once to set them.
		needs: []string{"BFE"},

		// Not a moment without a daemon: another user could answer DNS queries
		// for its names in the meantime.
		restarts:  []mgr.RecoveryAction{restart(0), restart(time.Second), restart(5 * time.Second), restart(10 * time.Second)},
		forget:    60,
		exitCodes: true,

		shutdown: uint32(exitTimeout.Milliseconds()),

		// Everything for the system and administrators. All others may see the
		// settings (1), the state (4, 8, 0x80) and this list (0x20000).
		access: "D:(A;;0xf01ff;;;SY)(A;;0xf01ff;;;BA)(A;;0x2008d;;;AU)",
	}
}

func (s settings) equal(other settings) bool {
	// Windows writes the same access list in other words than we do.
	for _, c := range []*settings{&s, &other} {
		if sd, err := windows.SecurityDescriptorFromString(c.access); err == nil {
			c.access = sd.String()
		}
	}
	return reflect.DeepEqual(s, other)
}

// report is what Windows says about the service.
type report struct {
	there  bool      // false also if it is being deleted
	state  svc.State // Stopped if there is none
	pid    int       // the daemon, until its process is gone, or 0
	failed bool      // it ended by itself, and Windows is going to start it again
}

// services is what a manager does with the service. Tests have their own.
type services interface {
	report() (report, error)

	// settings returns how the service is set up, and false if there is none.
	settings() (settings, bool, error)

	// configure sets the service up, and creates it if there is none.
	configure(settings) error

	// markStopped creates stoppedKey, or removes it.
	markStopped(bool) error

	start() error

	// stop tells the daemon to stop. It is no error if there is none, or if it
	// does not listen because it is starting or stopping.
	stop() error

	// end ends the process pid of the last report, whatever it is doing.
	end(pid int) error

	// remove deletes the service, which Windows does as soon as no program has it
	// open. It is no error if there is none.
	remove() error

	close()
}

// system is the real services.
type system struct {
	// process is the last daemon that report has seen. As long as it is open, no
	// other process gets the same ID.
	process windows.Handle
	pid     uint32
}

func (s *system) close() {
	if s.process != 0 {
		windows.CloseHandle(s.process)
		s.process, s.pid = 0, 0
	}
}

// open calls f with the service. It reports whether there is one.
func (s *system) open(access uint32, f func(*mgr.Service) error) (there bool, err error) {
	return withManager(windows.SC_MANAGER_CONNECT, func(m windows.Handle) (bool, error) {
		h, err := windows.OpenService(m, windows.StringToUTF16Ptr(serviceName), access)
		if err == windows.ERROR_SERVICE_DOES_NOT_EXIST {
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("opening the service: %w", err)
		}
		defer windows.CloseServiceHandle(h)
		return true, f(&mgr.Service{Name: serviceName, Handle: h})
	})
}

func withManager(access uint32, f func(windows.Handle) (bool, error)) (bool, error) {
	m, err := windows.OpenSCManager(nil, nil, access)
	if err != nil {
		return false, fmt.Errorf("connecting to Windows's service manager: %w", err)
	}
	defer windows.CloseServiceHandle(m)
	return f(m)
}

func (s *system) report() (report, error) {
	r := report{state: svc.Stopped}
	var q svc.Status
	there, err := s.open(windows.SERVICE_QUERY_STATUS, func(service *mgr.Service) (err error) {
		if q, err = service.Query(); err != nil || q.ProcessId == 0 || q.ProcessId == s.pid {
			return err
		}
		// Others than administrators cannot open it, and do not wait for its end.
		h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, q.ProcessId)
		if err != nil {
			return nil
		}
		// If it still is the service's now, it was when it was opened.
		if again, err := service.Query(); err != nil || again.ProcessId != q.ProcessId {
			windows.CloseHandle(h)
			return err
		}
		s.close()
		s.process, s.pid = h, q.ProcessId
		return nil
	})
	if err != nil {
		return r, fmt.Errorf("asking Windows about the service: %w", err)
	}
	if there {
		r.there = !keyHas(serviceKey, "DeleteFlag")
		r.state = q.State
		r.failed = q.State == svc.Stopped && q.Win32ExitCode != 0 &&
			q.Win32ExitCode != uint32(windows.ERROR_SERVICE_NEVER_STARTED) && !keyExists(serviceKey+`\`+stoppedKey)
	}
	switch {
	case q.ProcessId != 0:
		r.pid = int(q.ProcessId)
	case s.process != 0:
		// The daemon has said that it is done, but may still be there.
		if e, _ := windows.WaitForSingleObject(s.process, 0); e == uint32(windows.WAIT_TIMEOUT) {
			r.pid = int(s.pid)
		} else {
			s.close()
		}
	}
	return r, nil
}

func keyExists(path string) bool {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, path, registry.QUERY_VALUE)
	if err == nil {
		k.Close()
	}
	return err == nil
}

func keyHas(path, value string) bool {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, path, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	_, _, err = k.GetValue(value, nil)
	return err == nil
}

func (s *system) settings() (c settings, there bool, err error) {
	there, err = s.open(windows.SERVICE_ALL_ACCESS, func(service *mgr.Service) error {
		base, err := service.Config()
		if err != nil {
			return err
		}
		restarts, err := service.RecoveryActions()
		if err != nil {
			return err
		}
		forget, err := service.ResetPeriod()
		if err != nil {
			return err
		}
		exitCodes, err := service.RecoveryActionsOnNonCrashFailures()
		if err != nil {
			return err
		}
		var shutdown, n uint32
		if err := windows.QueryServiceConfig2(service.Handle, windows.SERVICE_CONFIG_PRESHUTDOWN_INFO, (*byte)(unsafe.Pointer(&shutdown)), uint32(unsafe.Sizeof(shutdown)), &n); err != nil {
			return err
		}
		sd, err := windows.GetSecurityInfo(service.Handle, windows.SE_SERVICE, windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			return err
		}
		c = settings{
			command: base.BinaryPathName, account: base.ServiceStartName, title: base.DisplayName, description: base.Description,
			kind: base.ServiceType, start: base.StartType, delayed: base.DelayedAutoStart, needs: base.Dependencies,
			restarts: restarts, forget: forget, exitCodes: exitCodes, shutdown: shutdown, access: sd.String(),
		}
		return nil
	})
	if err != nil {
		err = fmt.Errorf("reading how the service is set up: %w", err)
	}
	return c, there, err
}

func (s *system) configure(c settings) error {
	set := func(service *mgr.Service) error {
		sd, err := windows.SecurityDescriptorFromString(c.access)
		if err != nil {
			return err
		}
		list, _, err := sd.DACL()
		if err != nil {
			return err
		}
		return errors.Join(
			service.UpdateConfig(mgr.Config{
				BinaryPathName: c.command, ServiceStartName: c.account, DisplayName: c.title, Description: c.description,
				ServiceType: c.kind, StartType: c.start, DelayedAutoStart: c.delayed, Dependencies: c.needs, ErrorControl: mgr.ErrorNormal,
			}),
			service.SetRecoveryActions(c.restarts, c.forget),
			service.SetRecoveryActionsOnNonCrashFailures(c.exitCodes),
			windows.ChangeServiceConfig2(service.Handle, windows.SERVICE_CONFIG_PRESHUTDOWN_INFO, (*byte)(unsafe.Pointer(&c.shutdown))),
			windows.SetSecurityInfo(service.Handle, windows.SE_SERVICE, windows.DACL_SECURITY_INFORMATION, nil, nil, list, nil),
		)
	}
	there, err := s.open(windows.SERVICE_ALL_ACCESS, set)
	if there || err != nil {
		return err
	}
	_, err = withManager(windows.SC_MANAGER_CREATE_SERVICE, func(m windows.Handle) (bool, error) {
		// Only administrators can create one, so nobody was faster.
		h, err := windows.CreateService(m, windows.StringToUTF16Ptr(serviceName), windows.StringToUTF16Ptr(c.title), windows.SERVICE_ALL_ACCESS,
			c.kind, c.start, mgr.ErrorNormal, windows.StringToUTF16Ptr(c.command), nil, nil, nil, windows.StringToUTF16Ptr(c.account), nil)
		if err != nil {
			return false, err
		}
		defer windows.CloseServiceHandle(h)
		return true, set(&mgr.Service{Name: serviceName, Handle: h})
	})
	return err
}

var procRegCreateKeyEx = windows.NewLazySystemDLL("advapi32.dll").NewProc("RegCreateKeyExW")

func (s *system) markStopped(stopped bool) error {
	return markStopped(registry.LOCAL_MACHINE, serviceKey, stopped)
}

// markStopped makes the key called stoppedKey in the one at path, or removes it.
func markStopped(root registry.Key, path string, stopped bool) error {
	k, err := registry.OpenKey(root, path, registry.CREATE_SUB_KEY)
	if err != nil {
		return err
	}
	defer k.Close()
	if !stopped {
		if err := registry.DeleteKey(k, stoppedKey); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
		return nil
	}
	const volatile = 1
	var made windows.Handle
	if r, _, _ := procRegCreateKeyEx.Call(uintptr(k), uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(stoppedKey))), 0, 0,
		volatile, registry.QUERY_VALUE, 0, uintptr(unsafe.Pointer(&made)), 0); r != 0 {
		return syscall.Errno(r)
	}
	return registry.Key(made).Close()
}

func (s *system) start() error {
	there, err := s.open(windows.SERVICE_START, func(service *mgr.Service) error { return service.Start() })
	if err == nil && !there {
		err = windows.ERROR_SERVICE_DOES_NOT_EXIST
	}
	return err
}

func (s *system) stop() error {
	_, err := s.open(windows.SERVICE_STOP, func(service *mgr.Service) error {
		_, err := service.Control(svc.Stop)
		switch err {
		case windows.ERROR_SERVICE_NOT_ACTIVE, windows.ERROR_INVALID_SERVICE_CONTROL, windows.ERROR_SERVICE_CANNOT_ACCEPT_CTRL:
			return nil
		}
		return err
	})
	return err
}

func (s *system) end(pid int) error {
	if s.process == 0 || int(s.pid) != pid {
		return fmt.Errorf("process %d is not the daemon any more", pid)
	}
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, s.pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	return windows.TerminateProcess(h, 1)
}

func (s *system) remove() error {
	_, err := s.open(windows.DELETE, func(service *mgr.Service) error {
		if err := service.Delete(); err != windows.ERROR_SERVICE_MARKED_FOR_DELETE {
			return err
		}
		return nil
	})
	return err
}
