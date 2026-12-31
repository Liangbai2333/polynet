package easytiertest

import (
	"context"
	"net/netip"
	"slices"
	"testing"

	"github.com/tailscale/wireguard-go/tun"
	"github.com/tailscale/wireguard-go/tun/netstack"
)

// stackMTU is the MTU that EasyTier networks have for Polynet.
const stackMTU = 1280

// Stack gives the node a network stack, for programs that connect and listen
// like the ones on a device. It takes all of Packets. Call it once.
func (n *Node) Stack(t testing.TB) *netstack.Net {
	t.Helper()
	stack, receive := NewStack(t, n.addr, func(pkt []byte) { _ = n.Send(context.Background(), pkt) })
	go func() {
		for pkt := range n.Packets() {
			receive(pkt)
		}
	}()
	return stack
}

// NewStack returns a network stack that has the address addr and hands its
// packets to send, and a function that gives it the packets for it.
func NewStack(t testing.TB, addr netip.Addr, send func(pkt []byte)) (stack *netstack.Net, receive func(pkt []byte)) {
	t.Helper()
	dev, stack, err := netstack.CreateNetTUN([]netip.Addr{addr}, nil, stackMTU)
	if err != nil {
		t.Fatalf("easytiertest: %v", err)
	}
	// dev stays open: Close panics if the stack is sending a packet.
	go func() {
		slab := make([]byte, stackMTU+2*tun.ReadPacketSpacing)
		packets := make([]tun.ReadPacket, 1)
		for {
			if _, err := dev.Read(slab, packets); err != nil {
				return
			}
			p := packets[0]
			send(slices.Clone(slab[p.Offset : p.Offset+p.Size]))
		}
	}()
	return stack, func(pkt []byte) { _, _ = dev.Write([][]byte{pkt}, 0) }
}
