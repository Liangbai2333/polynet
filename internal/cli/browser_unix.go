//go:build unix

package cli

import (
	"os/exec"
	"runtime"
)

func openInBrowser(url string) error {
	program := "xdg-open"
	if runtime.GOOS == "darwin" {
		program = "open"
	}
	// xdg-open may stay alive for the browser's entire lifetime.
	cmd := exec.Command(program, url)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}
