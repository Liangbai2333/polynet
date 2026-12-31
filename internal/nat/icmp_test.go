package nat

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/liangbai2333/polynet/internal/nat/nattest"
)

func TestICMPErrors(t *testing.T) {
	// The peer reporting the error need not be the quoted peer.
	for _, kind := range []byte{unreachable, timeExceeded, parameterProblem} {
		for _, proto := range []byte{tcp, udp, icmp} {
			t.Run(fmt.Sprintf("type%d/proto%d", kind, proto), func(t *testing.T) {
				d := nattest.New()
				defer d.Close()
				e := New(d, nil)
				var sent []byte
				b := openPort("", sender(func(p []byte) bool {
					sent = bytes.Clone(p)
					return true
				}))
				e.SetSnapshot(tables(openPort("", nil), b))
				payload := []byte("payload with odd size")
				for _, n := range []int{0, 7, 8, 17, 18, 65535} {
					out := datagram(fake, local, proto, 8, payload)
					wantOut := translatedQuote(out, datagram(peer, selfB, proto, 8, payload), n)
					outbound(e, icmpError(local, other, kind, out[:len(wantOut)]))
					checkPacket(t, sent, icmpError(selfB, other, kind, wantOut))
					in := datagram(selfB, peer, proto, 8, payload)
					wantIn := translatedQuote(in, datagram(local, fake, proto, 8, payload), n)
					inbound(e.Receiver(b), icmpError(other, selfB, kind, in[:len(wantIn)]))
					checkPacket(t, receive(t, d), icmpError(other, local, kind, wantIn))
				}
				counters(t, &b.Counters, 6, 6, nil)
			})
		}
	}
}

func TestICMPPolicy(t *testing.T) {
	d := nattest.New()
	defer d.Close()
	e := New(d, nil)
	b := openPort("", sender(func([]byte) bool { return true }))
	a := openPort("", nil)
	e.SetSnapshot(tables(a, b))
	inbound(e.Receiver(a), icmpError(peer, selfA, unreachable, datagram(selfA, other, udp, 0, nil)))
	counters(t, &a.Counters, 0, 0, map[string]uint64{"bad_source": 1})
	r := e.Receiver(b)
	// An unrelated address, a different network's peer, a wrong local
	// endpoint, and missing or non-IPv4 addresses are all untrusted.
	invalid := datagram(selfB, peer, udp, 0, nil)
	invalid[0] = 0x65
	for _, q := range [][]byte{
		datagram(selfB, fake, udp, 0, nil),
		datagram(selfA, peer, tcp, 0, nil),
		invalid,
		invalid[:8],
		nil,
	} {
		inbound(r, icmpError(peer, selfB, unreachable, q))
	}
	inbound(r, icmpError(peer, selfB, redirect, datagram(selfB, peer, udp, 0, nil)))
	for _, q := range [][]byte{
		datagram(peer, local, tcp, 0, nil), // local representation belongs to A
		datagram(selfA, local, udp, 0, nil),
		datagram(fake, selfB, udp, 0, nil),
		invalid[:8],
		nil,
	} {
		outbound(e, icmpError(local, fake, parameterProblem, q))
	}
	counters(t, &b.Counters, 0, 0, map[string]uint64{"bad_source": 6})
	counters(t, e.Counters(), 0, 0, map[string]uint64{"not_local": 5})
}
