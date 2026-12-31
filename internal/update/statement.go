// Package update is how the installed service gets a newer version without an
// administrator's password (docs/decisions.md ADR-041): the signature that says
// which programs may take the daemon's place, and what the daemon does with a
// program that a client sends it.
package update

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/mod/semver"
)

// Statement is what a signature says about a program.
type Statement struct {
	Version  string // as the program says it, "v0.2.0"
	Platform string // GOOS and GOARCH, "darwin/arm64"
	SHA256   [sha256.Size]byte
}

// The lines of a signature file: a statement, and the signature of exactly
// those bytes. The first line keeps a signature of anything else from being
// one of a program.
const (
	header          = "polynet program\n"
	versionPrefix   = "version "
	platformPrefix  = "platform "
	sumPrefix       = "sha256 "
	signaturePrefix = "signature "
)

// MaxSignature is more than any signature file has, in bytes.
const MaxSignature = 4 << 10

// Errors of Open.
var (
	// ErrUntrusted means that the signature was not made with the key, or not
	// for this text.
	ErrUntrusted = errors.New("the signature is not valid for this version of Polynet")
	errMalformed = errors.New("this is not the signature of a program")
)

func (s Statement) text() []byte {
	return fmt.Appendf(nil, "%s%s%s\n%s%s\n%s%x\n", header, versionPrefix, s.Version, platformPrefix, s.Platform, sumPrefix, s.SHA256)
}

// Sign returns the contents of a signature file for s. It refuses versions that
// Newer cannot compare, and programs with changes that are in no commit, whose
// version says nothing about what is in them.
func Sign(key ed25519.PrivateKey, s Statement) ([]byte, error) {
	switch {
	case !semver.IsValid(s.Version):
		return nil, fmt.Errorf("%q is not a version that can be compared with others", s.Version)
	case strings.HasSuffix(s.Version, "+dirty"):
		return nil, fmt.Errorf("version %s has changes that are not committed", s.Version)
	}
	text := s.text()
	if _, err := parse(text); err != nil {
		return nil, err
	}
	signature := base64.StdEncoding.EncodeToString(ed25519.Sign(key, text))
	return fmt.Appendf(text, "%s%s\n", signaturePrefix, signature), nil
}

// Open returns the statement in a signature file if it was signed with the
// private part of key. Nothing in the file is looked at before that is certain.
func Open(key ed25519.PublicKey, file []byte) (Statement, error) {
	if len(key) != ed25519.PublicKeySize {
		return Statement{}, ErrUntrusted
	}
	if len(file) > MaxSignature {
		return Statement{}, errMalformed
	}
	i := bytes.LastIndex(file, []byte("\n"+signaturePrefix))
	if i < 0 {
		return Statement{}, errMalformed
	}
	text, last := file[:i+1], string(file[i+1+len(signaturePrefix):])
	signature, err := base64.StdEncoding.DecodeString(last)
	// Decoding ignores the ends of lines, wherever they are.
	if err != nil || base64.StdEncoding.EncodeToString(signature)+"\n" != last {
		return Statement{}, errMalformed
	}
	if !ed25519.Verify(key, text, signature) {
		return Statement{}, ErrUntrusted
	}
	return parse(text)
}

// parse is the opposite of text, and refuses everything that text does not
// return.
func parse(text []byte) (Statement, error) {
	rest, ok := strings.CutPrefix(string(text), header)
	lines := strings.Split(rest, "\n")
	if !ok || len(lines) != 4 {
		return Statement{}, errMalformed
	}
	s := Statement{
		Version:  strings.TrimPrefix(lines[0], versionPrefix),
		Platform: strings.TrimPrefix(lines[1], platformPrefix),
	}
	sum, err := hex.DecodeString(strings.TrimPrefix(lines[2], sumPrefix))
	if err != nil || len(sum) != len(s.SHA256) {
		return Statement{}, errMalformed
	}
	copy(s.SHA256[:], sum)
	if !semver.IsValid(s.Version) || !bytes.Equal(s.text(), text) {
		return Statement{}, errMalformed
	}
	return s, nil
}

// Newer reports whether version a is later than b, in the order of Semantic
// Versioning. Builds of commits that have no release count too: Go puts the
// time of the commit into their version. It is false if one of them is no
// version that can be compared, like "(devel)", and what is behind a "+" does
// not count. The macOS app has the same rules (PolynetModel, struct Version).
func Newer(a, b string) bool {
	return semver.IsValid(a) && semver.IsValid(b) && semver.Compare(a, b) > 0
}
