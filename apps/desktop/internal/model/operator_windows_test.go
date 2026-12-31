package model_test

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"testing"

	. "github.com/liangbai2333/polynet/apps/desktop/internal/model"
)

// The tests run themselves in the place of polynet. Then they only say what they
// were started with.
const asPolynet = "POLYNET_TEST_AS_POLYNET"

func init() {
	if os.Getenv(asPolynet) != "" {
		json.NewEncoder(os.Stdout).Encode(os.Args[1:])
		os.Exit(0)
	}
}

// TestCommandInTerminals has the terminals of Windows run the command for every
// name. Polynet gets the name as it is, or at least another one, and nothing else is
// run.
func TestCommandInTerminals(t *testing.T) {
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range accounts {
		command := CommandToAllow(tt.name)
		if command == "" {
			continue
		}
		rest := strings.TrimPrefix(command, "polynet")
		powershell := exec.Command("powershell", "-NoLogo", "-NoProfile", "-NonInteractive", "-Command",
			"[Console]::OutputEncoding = [Text.Encoding]::UTF8; & '"+strings.ReplaceAll(program, "'", "''")+"'"+rest)
		cmd := exec.Command("cmd")
		cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: fmt.Sprintf(`cmd /d /s /c ""%s"%s"`, program, rest)}
		for terminal, run := range map[string]*exec.Cmd{"PowerShell": powershell, "cmd": cmd} {
			run.Env = append(os.Environ(), asPolynet+"=1")
			out, err := run.CombinedOutput()
			var got []string
			if err != nil || json.Unmarshal(out, &got) != nil {
				t.Errorf("%s: %s: %v\n%s", terminal, command, err, out)
				continue
			}
			same := slices.Equal(got, []string{"install", "--operator", tt.name})
			if want := terminal == "PowerShell" || tt.cmd; same != want || len(got) != 3 {
				t.Errorf("%s: %s: polynet gets %q", terminal, command, got)
			}
		}
	}
}
