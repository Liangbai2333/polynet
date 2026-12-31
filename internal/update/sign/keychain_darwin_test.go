package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"path/filepath"
	"strings"
	"testing"
)

// TestKeychain uses a keychain of its own. Reading a key that storeKey has made
// would ask the user, so the one that it reads was put there in another way.
func TestKeychain(t *testing.T) {
	keychainFile = filepath.Join(t.TempDir(), "test.keychain-db")
	t.Cleanup(func() { keychainFile = "" })
	before, err := security("list", "list-keychains")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := security("", "create-keychain", "-p", "x"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if after, err := security("list", "list-keychains"); err != nil || after != before {
			t.Errorf("the user's list of keychains is %q now, %v; it was %q", after, err, before)
		}
	})

	if err := run([]string{"new", "keychain:polynet-test"}, nil); err != nil {
		t.Fatal(err)
	}
	var first, second bytes.Buffer
	if err := run([]string{"public", "keychain:polynet-test"}, &first); err != nil {
		t.Fatal(err)
	}
	if key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(first.String())); err != nil || len(key) != ed25519.PublicKeySize {
		t.Errorf("the public part is %q", first.String())
	}
	if err := run([]string{"new", "keychain:polynet-test"}, nil); err == nil {
		t.Error("a key can be replaced")
	}
	if err := run([]string{"public", "keychain:polynet-test"}, &second); err != nil || second.String() != first.String() {
		t.Errorf("after that the public part is %q, %v", second.String(), err)
	}
	// Nobody can read it without being asked.
	if text, err := security("", "dump-keychain", "-a"); err != nil || strings.Contains(text, "applications (1)") || !strings.Contains(text, "applications (0)") {
		t.Errorf("who may read the key, %v:\n%s", err, text)
	}

	_, key, _ := ed25519.GenerateKey(nil)
	seed := base64.StdEncoding.EncodeToString(key.Seed())
	if _, err := security("", "add-generic-password", "-a", account, "-s", "polynet-open", "-A", "-w", seed); err != nil {
		t.Fatal(err)
	}
	if got, err := readKey("keychain:polynet-open"); err != nil || !got.Equal(key) {
		t.Errorf("the key that was read is another one: %v", err)
	}
	if _, err := security("", "add-generic-password", "-a", account, "-s", "polynet-bad", "-A", "-w", "hunter2"); err != nil {
		t.Fatal(err)
	}
	if _, err := readKey("keychain:polynet-bad"); err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Errorf("reading something else: %v", err)
	}
	for _, name := range []string{"", "Polynet", "a b", `a" -w x`, "a\nb"} {
		if err := storeKey(name, key); err == nil {
			t.Errorf("a key can have the name %q", name)
		}
	}
}
