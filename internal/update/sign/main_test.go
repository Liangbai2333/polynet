package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/liangbai2333/polynet/internal/update"
)

// TestSign goes through what scripts/build.sh does, with a program of another
// module that has a version.
func TestSign(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(dir, "keys", "key.pem")
	if err := run([]string{"new", key}, nil); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(key); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the key's file: %v, %v", info.Mode(), err)
	}
	if err := run([]string{"new", key}, nil); err == nil {
		t.Error("a key can be replaced")
	}
	var out bytes.Buffer
	if err := run([]string{"public", key}, &out); err != nil {
		t.Fatal(err)
	}
	public, err := base64.StdEncoding.DecodeString(strings.TrimSpace(out.String()))
	if err != nil {
		t.Fatal(err)
	}

	program, version := build(t, dir)
	signature := filepath.Join(dir, "program.sig")
	if err := run([]string{"program", key, program, signature}, nil); err != nil {
		t.Fatal(err)
	}
	file, err := os.ReadFile(signature)
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(program)
	if err != nil {
		t.Fatal(err)
	}
	want := update.Statement{Version: version, Platform: runtime.GOOS + "/" + runtime.GOARCH, SHA256: sha256.Sum256(content)}
	if got, err := update.Open(ed25519.PublicKey(public), file); err != nil || got != want {
		t.Errorf("signed %+v, %v; want %+v", got, err, want)
	}

	if err := os.Chmod(key, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"public", key}, &out); err == nil {
		t.Error("a key that others can read is used")
	}
}

// build makes a program from a repository with one commit, whose version Go
// takes from that.
func build(t *testing.T, dir string) (program, version string) {
	t.Helper()
	src := filepath.Join(dir, "src")
	for name, content := range map[string]string{
		"go.mod":  "module example.com/program\n\ngo 1.27\n",
		"main.go": "package main\n\nfunc main() {}\n",
	} {
		if err := os.MkdirAll(src, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(src, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	program = filepath.Join(dir, "program")
	for _, args := range [][]string{
		{"git", "init", "-q"}, {"git", "add", "."},
		{"git", "-c", "user.name=test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false", "commit", "-qm", "Test"},
		{"git", "tag", "v0.2.0"},
		{"go", "build", "-o", program, "."},
	} {
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Dir = src
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null", "GOFLAGS=")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", args, err, out)
		}
	}
	return program, "v0.2.0"
}
