package privilege

import (
	"runtime"
	"testing"
)

func TestCommand(t *testing.T) {
	want := "'sudo polynet install'"
	if runtime.GOOS == "windows" {
		want = "'polynet install' in a terminal opened as administrator"
	}
	if got := Command("polynet install"); got != want {
		t.Errorf("%s, want %s", got, want)
	}
}
