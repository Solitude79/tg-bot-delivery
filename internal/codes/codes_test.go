package codes

import (
	"bytes"
	"strings"
	"testing"
)

func TestNewPublicCode(t *testing.T) {
	seen := make(map[string]bool)
	for i := 0; i < 200; i++ {
		code, err := NewPublicCode()
		if err != nil {
			t.Fatalf("NewPublicCode: %v", err)
		}
		if len(code) != PublicCodeLen {
			t.Fatalf("len(%q) = %d, want %d", code, len(code), PublicCodeLen)
		}
		for _, r := range code {
			if !strings.ContainsRune(Alphabet, r) {
				t.Fatalf("code %q contains %q outside alphabet", code, r)
			}
		}
		if seen[code] {
			t.Fatalf("duplicate code %q in 200 tries", code)
		}
		seen[code] = true
	}
}

func TestEncryptDecrypt(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)

	enc, err := Encrypt(key, []byte("1234"))
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if enc == "1234" || enc == "" {
		t.Fatalf("Encrypt returned suspicious value %q", enc)
	}

	dec, err := Decrypt(key, enc)
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}
	if string(dec) != "1234" {
		t.Errorf("Decrypt = %q, want %q", dec, "1234")
	}

	enc2, err := Encrypt(key, []byte("1234"))
	if err != nil {
		t.Fatalf("Encrypt second time: %v", err)
	}
	if enc == enc2 {
		t.Error("Encrypt produced identical ciphertexts, nonce is not random")
	}

	wrongKey := bytes.Repeat([]byte{8}, 32)
	if _, err := Decrypt(wrongKey, enc); err == nil {
		t.Error("Decrypt with wrong key: expected error")
	}
}

func TestHashCode(t *testing.T) {
	key := []byte("secret")

	a := HashCode(key, "1234")
	b := HashCode(key, " 1234 ")
	if a != b {
		t.Errorf("HashCode should ignore surrounding spaces: %q != %q", a, b)
	}
	if len(a) != 64 {
		t.Errorf("len(HashCode) = %d, want 64", len(a))
	}

	c := HashCode(key, "12345")
	if a == c {
		t.Error("different codes produced the same hash")
	}
}
