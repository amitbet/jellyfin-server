package jf

import (
	"crypto/pbkdf2"
	"crypto/sha512"
	"encoding/base64"
	"testing"
)

func TestPBKDF2SHA512Host(t *testing.T) {
	saved := hostPBKDF2
	defer func() { hostPBKDF2 = saved }()
	salt := []byte("0123456789abcdef")
	calls := 0
	hostPBKDF2 = func(password string, salt []byte, iterations, length int) (string, error) {
		calls++
		k, _ := pbkdf2.Key(sha512.New, password, salt, iterations, length)
		return base64.StdEncoding.EncodeToString(k), nil
	}
	// Legacy iteration counts outside the host's range stay in the guest.
	for iterations, wantCalls := range map[int]int{210000: 1, 1000: 0} {
		calls = 0
		want, _ := pbkdf2.Key(sha512.New, "pw", salt, iterations, 64)
		if got := pbkdf2SHA512("pw", salt, iterations, 64); string(got) != string(want) || calls != wantCalls {
			t.Fatalf("%d iterations: wrong key or %d host calls", iterations, calls)
		}
	}
}
