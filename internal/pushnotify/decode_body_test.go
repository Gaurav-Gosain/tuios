package pushnotify

import (
	"bytes"
	"encoding/base64"
	"testing"
)

func TestDecodeBodyOpensBase64WithAnAAtTheKeyIDLength(t *testing.T) {
	phone, err := NewPhoneKey()
	if err != nil {
		t.Fatal(err)
	}
	pub, secret, err := ParseSubscriptionKeys(phone.P256dh(), phone.Auth())
	if err != nil {
		t.Fatal(err)
	}
	msg := []byte("hello")
	for range 10000 {
		sealed, err := Encrypt(pub, secret, msg)
		if err != nil {
			t.Fatal(err)
		}
		text := base64.StdEncoding.EncodeToString(sealed)
		if text[saltLen+4] != p256PointLen {
			continue
		}
		plain, err := Decrypt(phone, DecodeBody([]byte(text)))
		if err != nil || !bytes.Equal(plain, msg) {
			t.Fatalf("Decrypt of %q: %q, %v", text, plain, err)
		}
		return
	}
	t.Fatal("no sealed body put an A at the key id length")
}
