package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
)

// A key can also be in the keychain of a Mac, as "keychain:NAME" instead of a file.
// The system then asks for the password of the keychain whenever the key is read,
// and not for its public part. Release keys are there: a program that runs under the
// maintainer's account cannot sign with them unnoticed (ADR-041).

const (
	keychainPrefix = "keychain:"
	account        = "polynet"
)

// keychainFile is a keychain other than the user's own, for tests.
var keychainFile string

func inKeychain(key string) (name string, ok bool) { return strings.CutPrefix(key, keychainPrefix) }

func security(input string, args ...string) (string, error) {
	if keychainFile != "" && input == "" {
		args = append(args, keychainFile)
	}
	cmd := exec.Command("/usr/bin/security", args...)
	cmd.Stdin = strings.NewReader(input)
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("security %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return out.String(), nil
}

// The name becomes a part of a command.
var keychainName = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// storeKey puts a new key into the keychain, with its public part as the comment. It
// does not replace one.
func storeKey(name string, key ed25519.PrivateKey) error {
	if !keychainName.MatchString(name) {
		return fmt.Errorf("%q cannot be the name of a key", name)
	}
	// An empty -T: no program may read it without asking, not even this one. The
	// command comes from the input, because others can see arguments.
	command := fmt.Sprintf("add-generic-password -a %s -s %s -j %s -T \"\" -w %s %s\n", account, name,
		publicText(key), base64.StdEncoding.EncodeToString(key.Seed()), keychainFile) // no spaces in any of it
	_, err := security(command, "-i")
	return err
}

// loadKey reads a key, for which the system asks the user.
func loadKey(name string) (ed25519.PrivateKey, error) {
	text, err := security("", "find-generic-password", "-a", account, "-s", name, "-w")
	if err != nil {
		return nil, err
	}
	// The error must not quote it.
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(text))
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("%s in the keychain is not an Ed25519 key", name)
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

var comment = regexp.MustCompile(`"icmt"<blob>="([A-Za-z0-9+/=]+)"`)

// keychainPublic returns the public part of a key without reading the key.
func keychainPublic(name string) (string, error) {
	text, err := security("", "find-generic-password", "-a", account, "-s", name)
	if err != nil {
		return "", err
	}
	match := comment.FindStringSubmatch(text)
	if match == nil {
		return "", errors.New("the key in the keychain does not have its public part with it")
	}
	return match[1], nil
}

func publicText(key ed25519.PrivateKey) string {
	return base64.StdEncoding.EncodeToString(key.Public().(ed25519.PublicKey))
}
