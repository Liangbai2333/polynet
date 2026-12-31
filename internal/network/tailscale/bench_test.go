package tailscale

import (
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tailscale/wireguard-go/tun"

	"github.com/liangbai2333/polynet/internal/network/tailscale/tailscaletest"
)

// BenchmarkSend is the cost of queueing one full-size packet. Emptying the
// queue is not timed.
func BenchmarkSend(b *testing.B) {
	n, err := New(Config{Name: "home", Hostname: "mac"}, Options{StateDir: b.TempDir()})
	if err != nil {
		b.Fatal(err)
	}
	d := newMemTUN(nil)
	n.dev.Store(d)
	defer d.Close()
	pkt := make([]byte, memTUNMTU)
	slab := make([]byte, 1<<17)
	meta := make([]tun.ReadPacket, readBatch)
	b.ReportAllocs()
	for b.Loop() {
		if !n.Send(pkt) {
			b.StopTimer()
			for len(d.queue) > 0 {
				d.Read(slab, meta)
			}
			b.StartTimer()
			n.Send(pkt)
		}
	}
}

// BenchmarkThroughput sends 1228-byte UDP packets from one network to
// another over the loopback interface, as fast as Send takes them. Both ends
// encrypt and decrypt in this process.
func BenchmarkThroughput(b *testing.B) {
	c := tailscaletest.Start(b, tailscaletest.Options{Login: tailscaletest.LoginAuto})
	x := newTestNetwork(b, c, "x", "")
	y := newTestNetwork(b, c, "y", "")
	var got, last atomic.Int64 // packets, and when the last one came
	count := func(bufs [][]byte, offset int) {
		got.Add(int64(len(bufs)))
		last.Store(time.Now().UnixNano())
	}
	y.opts.Receive = count
	x.start(b)
	y.start(b)
	src, dst := netip.AddrPortFrom(x.addr4(b), 40000), netip.AddrPortFrom(y.addr4(b), 9000)
	pkt := udpPacket(src, dst, make([]byte, 1200))

	for deadline := time.Now().Add(30 * time.Second); got.Load() == 0; {
		if time.Now().After(deadline) {
			b.Fatal("nothing arrives")
		}
		time.Sleep(20 * time.Millisecond)
		x.Send(pkt)
	}
	time.Sleep(200 * time.Millisecond)

	b.SetBytes(int64(len(pkt)))
	b.ReportAllocs()
	got.Store(0)
	full := 0
	start := time.Now()
	for b.Loop() {
		for !x.Send(pkt) {
			full++
			time.Sleep(20 * time.Microsecond)
		}
	}
	for before := int64(-1); before != got.Load(); { // let the queues drain
		before = got.Load()
		time.Sleep(100 * time.Millisecond)
	}
	took := time.Duration(last.Load() - start.UnixNano())
	b.ReportMetric(float64(got.Load())*float64(len(pkt))*8/took.Seconds()/1e6, "Mbit/s")
	b.ReportMetric(100*(1-float64(got.Load())/float64(b.N)), "%lost")
	b.ReportMetric(float64(full)/float64(b.N), "full/op")
}
