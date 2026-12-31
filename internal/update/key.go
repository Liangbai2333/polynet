package update

import (
	"crypto/ed25519"
	"encoding/base64"
)

// publicKey is the key whose signatures this program accepts, in base64.
// scripts/build.sh sets it when it builds with a signing key. Without one, a
// daemon accepts no update, and a new version needs an administrator's
// password.
var publicKey string

// Key returns the key whose signatures this program accepts, or nil if it was
// built without one.
func Key() ed25519.PublicKey {
	key, err := base64.StdEncoding.DecodeString(publicKey)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return nil
	}
	return key
}
