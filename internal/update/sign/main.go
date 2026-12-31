// Sign makes the key and the signatures with which the installed service gets a
// newer version without a password (docs/decisions.md ADR-041). It is not part
// of Polynet: scripts/build.sh runs it.
//
//	sign new KEY                    makes a key and writes it to KEY
//	sign public KEY                 prints its public part, for update.publicKey
//	sign program KEY PROGRAM FILE   signs a polynet program, and writes that to FILE
//	sign feed KEY TOOL VERSION IMAGE FILE
//	                                signs the disk image of the Mac app with a key of
//	                                its own, and writes the feed for the apps to FILE.
//	                                TOOL is Sparkle's sign_update
//
// KEY is the path of a file, or keychain:NAME.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"debug/buildinfo"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/liangbai2333/polynet/internal/update"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "sign:", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	switch {
	case len(args) == 2 && args[0] == "new":
		return newKey(args[1])
	case len(args) == 2 && args[0] == "public":
		public, err := publicPart(args[1])
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, public)
		return err
	case len(args) == 4 && args[0] == "program":
		return signProgram(args[1], args[2], args[3])
	case len(args) == 6 && args[0] == "feed":
		return writeFeed(args[1], args[2], args[3], args[4], args[5])
	}
	return errors.New("usage: sign new KEY | sign public KEY | sign program KEY PROGRAM FILE | sign feed KEY TOOL VERSION IMAGE FILE")
}

// newKey does not replace a key that is there: the services that know it would
// need a password once more.
func newKey(path string) error {
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	if name, ok := inKeychain(path); ok {
		return storeKey(name, key)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	return errors.Join(pem.Encode(f, &pem.Block{Type: "PRIVATE KEY", Bytes: der}), f.Close())
}

func publicPart(path string) (string, error) {
	if name, ok := inKeychain(path); ok {
		return keychainPublic(name)
	}
	key, err := readKey(path)
	if err != nil {
		return "", err
	}
	return publicText(key), nil
}

func readKey(path string) (ed25519.PrivateKey, error) {
	if name, ok := inKeychain(path); ok {
		return loadKey(name)
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("other users can read %s; run 'chmod 600' on it", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	// The errors must not quote the file.
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, fmt.Errorf("%s has no key", path)
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if key, ok := parsed.(ed25519.PrivateKey); err == nil && ok {
		return key, nil
	}
	return nil, fmt.Errorf("%s has no Ed25519 key", path)
}

func signProgram(keyPath, program, path string) error {
	key, err := readKey(keyPath)
	if err != nil {
		return err
	}
	// What the program says itself, without running it.
	info, err := buildinfo.ReadFile(program)
	if err != nil {
		return err
	}
	s := update.Statement{Version: info.Main.Version}
	settings := make(map[string]string)
	for _, setting := range info.Settings {
		settings[setting.Key] = setting.Value
	}
	s.Platform = settings["GOOS"] + "/" + settings["GOARCH"]
	f, err := os.Open(program)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	h.Sum(s.SHA256[:0])
	signature, err := update.Sign(key, s)
	if err != nil {
		return fmt.Errorf("%s is not signed: %w", program, err)
	}
	return os.WriteFile(path, signature, 0o644)
}
