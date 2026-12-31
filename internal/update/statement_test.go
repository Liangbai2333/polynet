package update

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"testing"
)

func testKey(seed byte) ed25519.PrivateKey {
	return ed25519.NewKeyFromSeed(bytes.Repeat([]byte{seed}, ed25519.SeedSize))
}

func public(key ed25519.PrivateKey) ed25519.PublicKey { return key.Public().(ed25519.PublicKey) }

func statement() Statement {
	return Statement{"v0.2.0", "darwin/arm64", sha256.Sum256([]byte("a program"))}
}

// signRaw signs text as it is, whatever it is.
func signRaw(key ed25519.PrivateKey, text string) []byte {
	signature := base64.StdEncoding.EncodeToString(ed25519.Sign(key, []byte(text)))
	return []byte(text + signaturePrefix + signature + "\n")
}

func TestSignAndOpen(t *testing.T) {
	key := testKey(1)
	for _, version := range []string{"v0.2.0", "v0.0.0-20261228134113-c9a83d44d673", "v1.0.0-rc.1"} {
		want := statement()
		want.Version = version
		file, err := Sign(key, want)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := Open(public(key), file); err != nil || got != want {
			t.Errorf("Open(Sign(%+v)) = %+v, %v", want, got, err)
		}
	}
}

func TestSignRefuses(t *testing.T) {
	for name, change := range map[string]func(*Statement){
		"no version":          func(s *Statement) { s.Version = "" },
		"no comparable one":   func(s *Statement) { s.Version = "(devel)" },
		"uncommitted changes": func(s *Statement) { s.Version = "v0.0.0-20261228134113-c9a83d44d673+dirty" },
		"line in version":     func(s *Statement) { s.Version = "v0.2.0\nplatform linux/amd64" },
		"line in platform":    func(s *Statement) { s.Platform = "darwin/arm64\nsha256 00" },
	} {
		s := statement()
		change(&s)
		if file, err := Sign(testKey(1), s); err == nil {
			t.Errorf("%s: signed %q", name, file)
		}
	}
}

// No byte of the file can be another one, and none can be missing or added.
func TestOpenChanged(t *testing.T) {
	key := testKey(1)
	file, err := Sign(key, statement())
	if err != nil {
		t.Fatal(err)
	}
	for i := range file {
		for _, b := range []byte{file[i] ^ 1, file[i] ^ 0x20, '\n', ' '} {
			if b == file[i] {
				continue
			}
			changed := bytes.Clone(file)
			changed[i] = b
			if s, err := Open(public(key), changed); err == nil {
				t.Errorf("byte %d can be %q instead of %q: %+v", i, b, file[i], s)
			}
		}
		for _, more := range []byte{'\n', '\r', ' ', 'A', '='} {
			if s, err := Open(public(key), slices.Insert(bytes.Clone(file), i, more)); err == nil {
				t.Errorf("%q can be inserted at %d: %+v", more, i, s)
			}
		}
		if s, err := Open(public(key), file[:i]); err == nil {
			t.Errorf("the first %d bytes are enough: %+v", i, s)
		}
	}
	for _, more := range []string{"\n", " ", "x", string(file)} {
		if _, err := Open(public(key), append(bytes.Clone(file), more...)); err == nil {
			t.Errorf("%q can follow", more)
		}
	}
}

func TestOpenOtherKey(t *testing.T) {
	file, err := Sign(testKey(1), statement())
	if err != nil {
		t.Fatal(err)
	}
	for name, key := range map[string]ed25519.PublicKey{
		"another": public(testKey(2)), "none": nil, "too short": public(testKey(1))[:31],
	} {
		if _, err := Open(key, file); !errors.Is(err, ErrUntrusted) {
			t.Errorf("%s: %v, want ErrUntrusted", name, err)
		}
	}
}

// Texts that Sign does not make are refused although the signature is right.
func TestOpenOtherText(t *testing.T) {
	key := testKey(1)
	good := string(statement().text())
	if _, err := Open(public(key), signRaw(key, good)); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"other purpose":  strings.Replace(good, "polynet program", "polynet config", 1),
		"no version":     strings.Replace(good, "version v0.2.0\n", "", 1),
		"bad version":    strings.Replace(good, "v0.2.0", "0.2.0", 1),
		"no prefix":      strings.Replace(good, "version v", "v", 1),
		"upper case sum": strings.Replace(good, "sha256 "+good[strings.Index(good, "sha256 ")+7:], "sha256 "+strings.ToUpper(good[strings.Index(good, "sha256 ")+7:]), 1),
		"short sum":      strings.TrimSuffix(good, good[len(good)-3:]) + "\n",
		"another line":   good + "more\n",
		"two versions":   strings.Replace(good, "version v0.2.0\n", "version v0.2.0\nversion v0.3.0\n", 1),
	} {
		if text == good {
			t.Fatalf("%s: the text is the good one", name)
		}
		if s, err := Open(public(key), signRaw(key, text)); err == nil {
			t.Errorf("%s: %+v", name, s)
		}
	}
}

func TestNewer(t *testing.T) {
	// Each is later than the one before.
	ordered := []string{
		"v0.0.0-20261228123515-e07fe40990cc", "v0.0.0-20261228134113-c9a83d44d673",
		"v0.1.0-rc.1", "v0.1.0", "v0.1.1-0.20270101000000-0123456789ab", "v0.1.1", "v0.2.0", "v0.10.0", "v1.0.0",
	}
	for i, a := range ordered {
		for j, b := range ordered {
			if got := Newer(a, b); got != (i > j) {
				t.Errorf("Newer(%s, %s) = %v", a, b, got)
			}
		}
	}
	for _, none := range []string{"", "unknown", "(devel)", "(devel) c9a83d44d673+dirty", "0.3.0"} {
		if Newer(none, "v0.1.0") || Newer("v0.1.0", none) {
			t.Errorf("%q is compared", none)
		}
	}
	if Newer("v0.1.0+dirty", "v0.1.0") || Newer("v0.1.0", "v0.1.0+dirty") {
		t.Error("what is behind a + counts")
	}
}

func TestKey(t *testing.T) {
	defer func(key string) { publicKey = key }(publicKey)
	want := public(testKey(1))
	for set, ok := range map[string]bool{
		base64.StdEncoding.EncodeToString(want): true, "": false, "AAAA": false, "not base64": false,
	} {
		publicKey = set
		if got := Key(); (got != nil) != ok || ok && !got.Equal(want) {
			t.Errorf("with %q: %x", set, got)
		}
	}
}
