package platform

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSecretBoxSealsAndOpens(t *testing.T) {
	dir := t.TempDir()
	box, err := NewSecretBox(filepath.Join(dir, "secretbox.key"))
	if err != nil {
		t.Fatal(err)
	}
	again, err := NewSecretBox(filepath.Join(dir, "secretbox.key"))
	if err != nil {
		t.Fatalf("reload key: %v", err)
	}
	first, err := box.Seal("cf-key-abc")
	if err != nil {
		t.Fatal(err)
	}
	second, err := box.Seal("cf-key-abc")
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("two seals of the same value produced identical bytes; nonce is not random")
	}
	if first == "cf-key-abc" {
		t.Fatal("sealed value equals the plain credential")
	}
	opened, err := again.Open(first, SecretVersionCurrent)
	if err != nil {
		t.Fatal(err)
	}
	if opened != "cf-key-abc" {
		t.Fatalf("opened = %q", opened)
	}
}

// Tampering must reach the ciphertext bytes: a bit flipped inside the base64
// text can land in the trailing padding bits of the final character, where the
// non-strict decoder does not report malformed input but instead re-derives a
// *different* byte string. That variant is therefore checked for the right
// diagnosis (damaged envelope) rather than only for a refusal, so the strict
// decoder cannot be dropped without a test failing.
func TestSecretBoxRejectsTamperedCiphertext(t *testing.T) {
	box, err := NewSecretBox(filepath.Join(t.TempDir(), "secretbox.key"))
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := box.Seal("cf-key-abc")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := base64.StdEncoding.DecodeString(sealed)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) <= 12+2 {
		t.Fatalf("sealed payload is only %d bytes", len(raw))
	}
	// Bit inside the GCM authentication tag.
	tag := append([]byte(nil), raw...)
	tag[len(tag)-1] ^= 0x01
	if _, err := box.Open(base64.StdEncoding.EncodeToString(tag), SecretVersionCurrent); err == nil {
		t.Fatal("tampered authentication tag opened successfully")
	}
	// Bit inside the ciphertext body.
	body := append([]byte(nil), raw...)
	body[12+2] ^= 0x80
	if _, err := box.Open(base64.StdEncoding.EncodeToString(body), SecretVersionCurrent); err == nil {
		t.Fatal("tampered ciphertext body opened successfully")
	}
	if _, err := box.Open(sealed[:len(sealed)-4], SecretVersionCurrent); err == nil {
		t.Fatal("truncated envelope opened successfully")
	}

	// Text-level tamper across payload shapes: payload%3==2 exercises the
	// trailing-padding-bit case.
	paddingBitCases := 0
	for _, plain := range []string{"a", "ab", "abc", "abcd"} {
		value, err := box.Seal(plain)
		if err != nil {
			t.Fatal(err)
		}
		payload, err := base64.StdEncoding.DecodeString(value)
		if err != nil {
			t.Fatal(err)
		}
		text := []byte(value)
		last := len(text) - 1
		for last >= 0 && text[last] == '=' {
			last--
		}
		before := text[last]
		text[last] ^= 0x01
		if text[last] == before {
			t.Fatal("tamper did not change the envelope text")
		}
		_, err = box.Open(string(text), SecretVersionCurrent)
		if err == nil {
			t.Fatalf("tampered envelope (%d-byte payload) opened successfully", len(payload))
		}
		if len(payload)%3 != 2 {
			continue
		}
		paddingBitCases++
		if !strings.Contains(err.Error(), "decode sealed secret") {
			t.Fatalf("non-canonical envelope (%d-byte payload) was not reported as a damaged envelope: %v",
				len(payload), err)
		}
	}
	if paddingBitCases == 0 {
		t.Fatal("no trailing-padding-bit case was exercised")
	}
}

func TestSecretBoxRejectsForeignKey(t *testing.T) {
	sealed, err := func() (string, error) {
		box, err := NewSecretBox(filepath.Join(t.TempDir(), "a", "secretbox.key"))
		if err != nil {
			return "", err
		}
		return box.Seal("cf-key-abc")
	}()
	if err != nil {
		t.Fatal(err)
	}
	other, err := NewSecretBox(filepath.Join(t.TempDir(), "b", "secretbox.key"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Open(sealed, SecretVersionCurrent); err == nil {
		t.Fatal("secret opened with a different sealing key")
	}
}

// Rows written before at-rest encryption existed must stay readable so an
// existing installation is not locked out of its own provider key.
func TestSecretBoxOpensLegacyPlaintext(t *testing.T) {
	box, err := NewSecretBox(filepath.Join(t.TempDir(), "secretbox.key"))
	if err != nil {
		t.Fatal(err)
	}
	opened, err := box.Open("legacy-plain-key", SecretVersionPlaintext)
	if err != nil {
		t.Fatal(err)
	}
	if opened != "legacy-plain-key" {
		t.Fatalf("legacy open = %q", opened)
	}
	if _, err := box.Open("anything", 99); err == nil {
		t.Fatal("unknown envelope version accepted")
	}
}

func TestSecretBoxRequiresKeyPath(t *testing.T) {
	if _, err := NewSecretBox(""); err == nil {
		t.Fatal("empty key path accepted")
	}
}

// TestSecretKeyFileIsOwnerOnly checks the requested mode where the OS honours
// POSIX permission bits. On Windows os.FileMode cannot express an owner-only
// ACL, so the mode assertion is not meaningful there: the key file is created
// but restricting it further needs an explicit ACL change, which is recorded
// as a platform limitation rather than claimed as covered here.
func TestSecretKeyFileIsOwnerOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secretbox.key")
	if _, err := NewSecretBox(path); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		if info.Size() != secretKeySize {
			t.Fatalf("secret key size = %d, want %d", info.Size(), secretKeySize)
		}
		t.Skip("Windows os.FileMode cannot express an owner-only ACL")
	}
	if info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("secret key mode = %v, want owner-only", info.Mode().Perm())
	}
}
