package winfirewall

import (
	"net/netip"
	"testing"
)

func TestIncomplete(t *testing.T) {
	for _, r := range []Rule{{}, {Name: "x"}, {Program: `C:\x.exe`}, {LocalAddr: netip.MustParseAddr("192.0.2.1")}} {
		if err := Add(r); err == nil {
			t.Errorf("added %+v", r)
			Remove(r.Name)
		}
	}
}
