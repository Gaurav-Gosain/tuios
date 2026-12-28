package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2"

	"github.com/Gaurav-Gosain/tuios/internal/dial"
)

type fakeKeychain struct {
	kept   map[string][]byte
	locked error
}

func (k *fakeKeychain) Get(name string) ([]byte, error) {
	if k.locked != nil {
		return nil, k.locked
	}
	v, ok := k.kept[name]
	if !ok {
		return nil, mygo.ErrSecretNotFound
	}
	return v, nil
}

func (k *fakeKeychain) Set(name string, value []byte, options ...mygo.SecretOptions) error {
	if k.locked != nil {
		return k.locked
	}
	if len(options) != 1 || !options[0].ThisDeviceOnly {
		return errors.New("a backup can take the key to another device")
	}
	k.kept[name] = value
	return nil
}

// TestTheKeyOfAniPhoneIsInTheKeychain: on iOS no file holds the key. The key
// of an older app moves with its pairings, and stays the same after that. A
// Keychain that does not answer gives an error and never a new key.
func TestTheKeyOfAniPhoneIsInTheKeychain(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "id_ed25519")
	_, old, err := dial.LoadKey(dir, "phone")
	if err != nil {
		t.Fatal(err)
	}
	chain := &fakeKeychain{kept: map[string][]byte{}, locked: errors.New("keychain error -25308")}
	store := deviceKey("ios", dir, chain)
	if _, _, err := dial.LoadKeyFrom(store, "phone"); !errors.Is(err, chain.locked) {
		t.Fatalf("a locked Keychain gives %v", err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("the old key is gone before the Keychain has it: %v", err)
	}
	chain.locked = nil
	for range 2 {
		_, pub, err := dial.LoadKeyFrom(store, "phone")
		if err != nil || pub != old {
			t.Fatalf("the key is %q, want %q (%v)", pub, old, err)
		}
	}
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the key is still in a file: %v", err)
	}

	fresh := t.TempDir()
	chain = &fakeKeychain{kept: map[string][]byte{}}
	_, first, err := dial.LoadKeyFrom(deviceKey("ios", fresh, chain), "phone")
	if err != nil {
		t.Fatal(err)
	}
	if _, again, err := dial.LoadKeyFrom(deviceKey("ios", fresh, chain), "phone"); err != nil || again != first {
		t.Fatalf("a new key does not stay: %q, then %q (%v)", first, again, err)
	}
	if left, _ := os.ReadDir(fresh); len(left) != 0 {
		t.Fatalf("a new key leaves files: %v", left)
	}
	if _, ok := deviceKey("android", fresh, chain).(dial.KeyFile); !ok {
		t.Fatal("Android does not keep its key file")
	}
}
