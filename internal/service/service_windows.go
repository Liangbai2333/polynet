package service

import (
	"context"
	"path/filepath"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"

	"github.com/liangbai2333/polynet/internal/dns"
	"github.com/liangbai2333/polynet/internal/osnet"
	"github.com/liangbai2333/polynet/internal/osnet/wintun"
)

func newManager(opts Options) (*manager, error) {
	dir, err := programFolder()
	if err != nil {
		return nil, err
	}
	c := &console{progress: opts.Progress}
	opts.Progress = c.say
	m := &manager{
		Options: opts, top: filepath.VolumeName(dir) + `\`,
		services: new(system),
		path:     systemPath(),
		firewall: systemFirewall{},
		cleanDNS: func() error { return osnet.CleanDNS(dns.ShortNames) },
		console:  c,
		deleteAtBoot: func(path string) {
			// Should this not work, it stays, and does no harm.
			windows.MoveFileEx(windows.StringToUTF16Ptr(path), nil, windows.MOVEFILE_DELAY_UNTIL_REBOOT)
		},
		try:           try,
		versionOf:     versionOf,
		ignoreSignals: c.leave,
		before:        func(string) error { return nil },
	}
	m.setPaths(dir, wintun.FileName)
	m.settings = ownSettings(m.program.path)
	return m, nil
}

func status(context.Context) State {
	s := new(system)
	defer s.close()
	r, err := s.report()
	switch {
	case err != nil:
		return Unknown
	case !r.there:
		return NotInstalled
	case r.failed:
		return Failing
	}
	switch r.state {
	case svc.Running, svc.StartPending:
		return Running
	case svc.Stopped, svc.StopPending:
		return Stopped
	}
	return Unknown
}
