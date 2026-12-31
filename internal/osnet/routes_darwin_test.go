package osnet

import (
	"slices"
	"testing"

	"golang.org/x/net/route"
	"golang.org/x/sys/unix"
)

// Exercise the wire format without opening a routing socket.
func TestRouteMessages(t *testing.T) {
	sock := routeSocket{index: 5}
	var rib []byte
	host := prefix("100.64.0.2/32")
	block := prefix("100.64.0.4/30")
	for _, dst := range []string{"100.64.0.2/32", "100.64.0.4/30", "100.64.0.5/32"} {
		p := prefix(dst)
		msg := sock.message(unix.RTM_ADD, p)
		if msg.Index != 5 || msg.Addrs[unix.RTAX_GATEWAY].(*route.LinkAddr).Index != 5 {
			t.Errorf("wrong output interface for %v", p)
		}
		if (msg.Flags&unix.RTF_HOST != 0) != p.IsSingleIP() {
			t.Errorf("wrong host flag for %v", p)
		}
		msg.Type = unix.RTM_GET2
		if p == block {
			msg.Flags |= unix.RTF_IFSCOPE
		}
		if p != host && p != block {
			msg.Flags |= unix.RTF_WASCLONED
		}
		buf, err := msg.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		rib = append(rib, buf...)
	}
	// A /32 netmask can coexist with the host route at the same address.
	mask := sock.message(unix.RTM_GET2, host)
	mask.Flags &^= unix.RTF_HOST
	mask.Addrs = append(mask.Addrs, &route.Inet4Addr{IP: [4]byte{255, 255, 255, 255}})
	buf, err := mask.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	rib = append(rib, buf...)
	got, err := parseRoutes(rib)
	if err != nil {
		t.Fatal(err)
	}
	if want := []entry{on(host, 5), {dst: block, index: 5, scoped: true}, {dst: host, index: 5}}; !slices.Equal(got, want) {
		t.Errorf("routes = %v, want %v", got, want)
	}
}

func TestParseDefaults(t *testing.T) {
	const gateway, scoped = unix.RTF_GATEWAY, unix.RTF_IFSCOPE
	get := func(index uint16, dst string, flags int32) []byte {
		b := routeMessage(unix.RTM_GET2, dst, func(r *testRoute) {
			r.Index = index
			r.Flags = r.Flags&^gateway | flags
		})
		return message(append(b, make([]byte, -len(b)&3)...)) // as in a table
	}
	for _, tt := range []struct {
		name string
		msg  []byte
		want []int
	}{
		{"IPv4", get(4, "0.0.0.0/0", gateway), []int{4}},
		{"IPv4 with a scope", get(5, "0.0.0.0/0", gateway|scoped), []int{5}},
		{"IPv6", get(6, "::/0", gateway), []int{6}},
		{"IPv6 with a scope", get(7, "::/0", gateway|scoped), []int{7}},
		{"without a router", get(8, "0.0.0.0/0", 0), nil},
		{"with a scope, without a router", get(8, "0.0.0.0/0", scoped), nil},
		{"IPv6 without a router", get(8, "::/0", 0), nil},
		{"other routes", slices.Concat(
			get(9, "10.0.0.0/8", gateway), get(9, "0.0.0.0/1", gateway), get(9, "0.0.0.0/32", gateway),
			get(9, "2001:db8::/32", gateway), get(9, "::/1", gateway),
		), nil},
		{"several", slices.Concat(get(4, "0.0.0.0/0", gateway), get(9, "10.0.0.0/8", gateway), get(5, "0.0.0.0/0", gateway|scoped)), []int{4, 5}},
	} {
		if got, err := parseDefaults(tt.msg); err != nil || !slices.Equal(got, tt.want) {
			t.Errorf("%s: %v, %v, want %v", tt.name, got, err, tt.want)
		}
	}
	// Reading this computer's routes changes nothing.
	if _, err := readDefaults(); err != nil {
		t.Error(err)
	}
}
