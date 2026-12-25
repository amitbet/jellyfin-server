// Not a port: password hashing through the host.
//
// Jellyfin's PBKDF2-SHA512 with 210 000 iterations takes about 2.7 s of
// guest CPU in the Wasm sandbox (calls are serialized, the budget is 10 s,
// and slower machines are several times slower). The agent's
// host.crypto.pbkdf2 computes it natively with hash "SHA-512". The guest
// computes parameters outside the host's limits itself.
package jf

import (
	"crypto/pbkdf2"
	"crypto/sha512"
	"encoding/base64"

	"github.com/amitbet/dynapp-agent/wasmserver"
)

// Host limits of crypto.pbkdf2.
const (
	hostPBKDF2MinIter  = 100000
	hostPBKDF2MaxIter  = 2000000
	hostPBKDF2MinSalt  = 8
	hostPBKDF2MaxSalt  = 1024
	hostPBKDF2MaxPass  = 4096
	hostPBKDF2MaxBytes = 64
)

// hostPBKDF2 is the host call (a variable for tests).
var hostPBKDF2 = func(password string, salt []byte, iterations, length int) (string, error) {
	var out string
	err := wasmserver.Call("crypto.pbkdf2", map[string]any{"password": password, "salt": base64.StdEncoding.EncodeToString(salt),
		"iterations": iterations, "length": length, "hash": "SHA-512"}, &out)
	return out, err
}

// pbkdf2SHA512 derives a PBKDF2-HMAC-SHA512 key, on the host when the
// parameters are within its limits.
func pbkdf2SHA512(password string, salt []byte, iterations, length int) []byte {
	if iterations >= hostPBKDF2MinIter && iterations <= hostPBKDF2MaxIter && len(salt) >= hostPBKDF2MinSalt && len(salt) <= hostPBKDF2MaxSalt &&
		len(password) <= hostPBKDF2MaxPass && length >= 16 && length <= hostPBKDF2MaxBytes {
		if out, err := hostPBKDF2(password, salt, iterations, length); err == nil {
			if key, err := base64.StdEncoding.DecodeString(out); err == nil && len(key) == length {
				return key
			}
		}
	}
	key, _ := pbkdf2.Key(sha512.New, password, salt, iterations, length)
	return key
}
