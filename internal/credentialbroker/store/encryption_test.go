package store

import (
	"encoding/base64"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadKEK(t *testing.T) {
	raw := testKEK()
	base64Raw := base64.StdEncoding.EncodeToString(raw)
	hexRaw := hex.EncodeToString(raw)
	dir := t.TempDir()
	path := filepath.Join(dir, "kek")
	if err := os.WriteFile(path, []byte(base64Raw+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		env  string
		path string
	}{
		{name: "raw env", env: string(raw)},
		{name: "base64 env", env: base64Raw},
		{name: "base64url env", env: base64.RawURLEncoding.EncodeToString(raw)},
		{name: "hex env", env: hexRaw},
		{name: "file", path: path},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := LoadKEK(tc.env, tc.path)
			if err != nil {
				t.Fatalf("LoadKEK: %v", err)
			}
			if string(got) != string(raw) {
				t.Fatalf("KEK mismatch")
			}
		})
	}

	if _, err := LoadKEK("short", ""); err == nil {
		t.Fatal("accepted short KEK")
	}
	if _, err := LoadKEK("", ""); err == nil {
		t.Fatal("accepted empty KEK")
	}
	if _, err := LoadKEK("", filepath.Join(dir, "missing")); err == nil {
		t.Fatal("accepted missing KEK file")
	}
}

func TestEncryptDecryptBindsAAD(t *testing.T) {
	box, err := newCipherBox(testKEK())
	if err != nil {
		t.Fatal(err)
	}
	ct, err := box.encrypt([]byte("secret"), []byte("aad-1"))
	if err != nil {
		t.Fatal(err)
	}
	pt, err := box.decrypt(ct, []byte("aad-1"))
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if string(pt) != "secret" {
		t.Fatalf("plaintext = %q", pt)
	}
	if _, err := box.decrypt(ct, []byte("aad-2")); err == nil {
		t.Fatal("decrypted with wrong AAD")
	}
	if _, err := box.encrypt([]byte("secret"), nil); err == nil {
		t.Fatal("encrypted with empty AAD")
	}
}
