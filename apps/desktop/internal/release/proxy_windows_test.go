package release

import "testing"

// It frees what Windows gives it, once each. It does not say what the settings are:
// there may be a password in them.
func TestSystemProxy(t *testing.T) {
	var p manualProxy
	for range 1000 {
		p = systemProxy()
	}
	t.Logf("a proxy is set: %v, with exceptions: %v", p.servers != "", p.except != "")
}
