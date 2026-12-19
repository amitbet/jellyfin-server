package jf

import (
	"crypto/pbkdf2"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"sync"
	"testing"
)

func TestPBKDF2SHA512Host(t *testing.T) {
	saved := hostPBKDF2
	defer func() { hostPBKDF2, hostSHA512Once, hostSHA512OK = saved, sync.Once{}, false }()
	salt := []byte("0123456789abcdef")
	want, _ := pbkdf2.Key(sha512.New, "pw", salt, 210000, 64)
	if got, _ := pbkdf2.Key(sha512.New, "dynapp-kat", salt, 100000, 64); base64.StdEncoding.EncodeToString(got) != pbkdf2KAT {
		t.Fatal("known answer constant is wrong")
	}
	calls := 0
	// An agent that ignores the hash argument answers PBKDF2-SHA256.
	hostPBKDF2 = func(password string, salt []byte, iterations, length int) (string, error) {
		calls++
		k, _ := pbkdf2.Key(sha256.New, password, salt, iterations, length)
		return base64.StdEncoding.EncodeToString(k), nil
	}
	hostSHA512Once, hostSHA512OK = sync.Once{}, false
	if got := pbkdf2SHA512("pw", salt, 210000, 64); string(got) != string(want) || calls != 1 {
		t.Fatalf("old agent: wrong key or %d host calls", calls)
	}
	// A current agent computes SHA-512 on the host.
	calls = 0
	hostPBKDF2 = func(password string, salt []byte, iterations, length int) (string, error) {
		calls++
		k, _ := pbkdf2.Key(sha512.New, password, salt, iterations, length)
		return base64.StdEncoding.EncodeToString(k), nil
	}
	hostSHA512Once, hostSHA512OK = sync.Once{}, false
	if got := pbkdf2SHA512("pw", salt, 210000, 64); string(got) != string(want) || calls != 2 {
		t.Fatalf("host: wrong key or %d host calls", calls)
	}
	// Legacy iteration counts outside the host's range stay in the guest.
	calls = 0
	pbkdf2SHA512("pw", salt, 1000, 64)
	if calls != 0 {
		t.Fatal("1000 iterations went to the host")
	}
}
