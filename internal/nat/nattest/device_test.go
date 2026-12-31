package nattest

import (
	"bytes"
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/tailscale/wireguard-go/tun"
)

func TestPackets(t *testing.T) {
	d := New()
	defer d.Close()
	if got := <-d.Events(); got != tun.EventUp {
		t.Fatalf("event = %v", got)
	}
	want := []byte{1, 2, 3}
	pkt := bytes.Clone(want)
	if err := d.Inject(t.Context(), pkt); err != nil {
		t.Fatal(err)
	}
	clear(pkt)
	slab := make([]byte, 2*tun.ReadPacketSpacing+len(want))
	ps := make([]tun.ReadPacket, d.BatchSize())
	n, err := d.Read(slab, ps)
	if n != 1 || err != nil || ps[0].Offset != tun.ReadPacketSpacing || ps[0].Size != len(want) {
		t.Fatalf("Read = %d, %v, packets %v", n, err, ps)
	}
	end := ps[0].Offset + ps[0].Size
	if !bytes.Equal(slab[ps[0].Offset:end], want) {
		t.Errorf("Read packet = %x", slab[ps[0].Offset:end])
	}
	if n, err := d.Write([][]byte{slab[:end]}, ps[0].Offset); n != 1 || err != nil {
		t.Fatalf("Write = %d, %v", n, err)
	}
	clear(slab)
	if got, err := d.Receive(t.Context()); !bytes.Equal(got, want) || err != nil {
		t.Errorf("Receive = %x, %v", got, err)
	}
	if err := d.Inject(t.Context(), want); err != nil {
		t.Fatal(err)
	}
	if n, err := d.Read(slab[:len(slab)-1], ps); n != 0 || !errors.Is(err, tun.ErrTooManySegments) {
		t.Errorf("short Read = %d, %v", n, err)
	}
}

func TestClose(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		full, empty := New(), New()
		ctx := t.Context()
		write := func() error {
			_, err := full.Write([][]byte{{1}}, 0)
			return err
		}
		for range cap(full.in) {
			if err := write(); err != nil {
				t.Fatal(err)
			}
		}
		for range cap(full.out) {
			if err := full.Inject(ctx, nil); err != nil {
				t.Fatal(err)
			}
		}
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		if err := full.Inject(canceled, nil); !errors.Is(err, context.Canceled) {
			t.Errorf("Inject canceled = %v", err)
		}
		if _, err := empty.Receive(canceled); !errors.Is(err, context.Canceled) {
			t.Errorf("Receive canceled = %v", err)
		}

		var wg sync.WaitGroup
		for name, op := range map[string]func() error{
			"Write":   write,
			"Inject":  func() error { return full.Inject(ctx, nil) },
			"Read":    func() error { _, err := empty.Read(nil, nil); return err },
			"Receive": func() error { _, err := empty.Receive(ctx); return err },
		} {
			wg.Go(func() {
				if err := op(); !errors.Is(err, os.ErrClosed) {
					t.Errorf("%s = %v", name, err)
				}
			})
		}
		synctest.Wait() // all four operations are blocked
		for range 4 {
			wg.Go(func() { full.Close(); empty.Close() })
		}
		wg.Wait()
		for _, d := range []*Device{full, empty} {
			<-d.Events() // EventUp
			select {
			case _, ok := <-d.Events():
				if ok {
					t.Error("Events still open")
				}
			default:
				t.Error("Events not closed")
			}
			if err := d.Inject(ctx, nil); !errors.Is(err, os.ErrClosed) {
				t.Errorf("Inject after Close = %v", err)
			}
			if _, err := d.Receive(ctx); !errors.Is(err, os.ErrClosed) {
				t.Errorf("Receive after Close = %v", err)
			}
		}
	})
}
