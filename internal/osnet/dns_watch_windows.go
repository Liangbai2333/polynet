package osnet

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// watchDNS is a source for the watcher: changes to the system's DNS settings that
// are not ours.
func (t *TUN) watchDNS(ctx context.Context, started func(), changed func(what string)) error {
	w, err := newKeyWatch(localRules, policyKey, tcpipKey)
	if err != nil {
		return err
	}
	interrupted := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		w.interrupt()
		close(interrupted)
	})
	defer func() {
		if !stop() {
			<-interrupted // it uses w
		}
		w.close()
	}()

	last := ""
	for first := true; ; first = false {
		// Watch before reading, so that no change is missed.
		if err := w.arm(); err != nil {
			return err
		}
		others, damaged, err := t.lookDNS()
		if err != nil {
			return err
		}
		if first {
			started()
		} else if others != last {
			changed("DNS settings")
		}
		if damaged {
			changed("Polynet's own DNS settings")
		}
		last = others
		if err := w.wait(ctx); err != nil {
			return err
		}
	}
}

// lookDNS returns the settings that are not ours, and whether ours are not as we
// have left them.
func (t *TUN) lookDNS() (others string, damaged bool, err error) {
	t.dns.mu.Lock() // SyncDNS may be in the middle of a change
	defer t.dns.mu.Unlock()
	r, err := readDNSRegistry()
	if err != nil {
		return "", false, err
	}
	return r.describe(t.search), !r.own(t.search).equal(t.dns.written), nil
}

// keyWatch waits for changes in registry keys and in all keys below them.
type keyWatch struct {
	paths []string // in machineKey
	keys  []registry.Key

	// events has one to end wait, and then one for each path. They cannot share
	// one: when Windows begins to watch a key, it resets the event, and with it
	// the change that another key has just had.
	events []windows.Handle
}

func newKeyWatch(paths ...string) (*keyWatch, error) {
	w := &keyWatch{paths: paths}
	for range len(paths) + 1 {
		e, err := windows.CreateEvent(nil, 1, 0, nil)
		if err != nil {
			w.close()
			return nil, fmt.Errorf("create an event: %w", err)
		}
		w.events = append(w.events, e)
	}
	return w, nil
}

// arm begins to watch, for one change. A key that does not exist is watched
// for in the one above it.
func (w *keyWatch) arm() error {
	w.disarm()
	for i, path := range w.paths {
		event := w.events[i+1]
		k, err := openNearest(path)
		if err != nil {
			return err
		}
		w.keys = append(w.keys, k)
		const filter = windows.REG_NOTIFY_CHANGE_NAME | windows.REG_NOTIFY_CHANGE_LAST_SET |
			windows.REG_NOTIFY_THREAD_AGNOSTIC // goroutines move between threads
		err = windows.RegNotifyChangeKeyValue(windows.Handle(k), true, filter, event, true)
		if errors.Is(err, windows.ERROR_KEY_DELETED) {
			err = windows.SetEvent(event) // just now; look again
		}
		if err != nil {
			return fmt.Errorf("watch %s: %w", path, err)
		}
	}
	return nil
}

func openNearest(path string) (registry.Key, error) {
	for {
		k, err := registry.OpenKey(machineKey, path, windows.KEY_NOTIFY)
		i := strings.LastIndex(path, `\`)
		if err == nil {
			return k, nil
		}
		if ignoreMissing(err) != nil || i < 0 {
			return 0, fmt.Errorf("open %s: %w", path, err)
		}
		path = path[:i]
	}
}

// disarm ends the watch. Closing a key signals its event.
func (w *keyWatch) disarm() {
	for _, k := range w.keys {
		k.Close()
	}
	w.keys = nil
	for _, e := range w.events[1:] {
		windows.ResetEvent(e)
	}
}

// wait returns nil after a change since arm, or an error after interrupt.
func (w *keyWatch) wait(ctx context.Context) error {
	_, err := windows.WaitForMultipleObjects(w.events, false, windows.INFINITE)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("wait for a change in the registry: %w", err)
	}
	return nil
}

func (w *keyWatch) interrupt() { windows.SetEvent(w.events[0]) }

func (w *keyWatch) close() {
	for _, k := range w.keys {
		k.Close()
	}
	for _, e := range w.events {
		windows.CloseHandle(e)
	}
}
