package pushnotify

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
)

// TestDecryptRFC8291AppendixA opens the example of RFC 8291, section 5, with
// the user agent's private key of its Appendix A, and opens what Encrypt
// makes for a new PhoneKey, also base64 encoded as ntfy hands it over. A key
// that is not the phone's does not open it.
func TestDecryptRFC8291AppendixA(t *testing.T) {
	b := func(s string) []byte {
		t.Helper()
		v, err := DecodeKey(strings.Join(strings.Fields(s), ""))
		if err != nil {
			t.Fatalf("decode %q: %v", s, err)
		}
		return v
	}
	k, err := ParsePhoneKey([]byte("q1dXpw3UpT5VOmu_cf_v6ih07Aems3njxI-JWgLcM94.BTBZMqHH6r4Tts7J_aSIgg"))
	if err != nil {
		t.Fatal(err)
	}
	if k.P256dh() != "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4" {
		t.Fatalf("ua_public %s does not match the RFC", k.P256dh())
	}
	body := append(b(`DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27ml
		mlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A8`), b(`8pfeW0KbunFT06SuDKoJH9Ql87S1QUrdirN6GcG7sFz1y1sqLgVi1VhjVkHsUoEs
		bI_0LpXMuGvnzQ`)...)
	got, err := Decrypt(k, body)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "When I grow up, I want to be a watermelon" {
		t.Fatalf("Decrypt of the RFC 8291 example: %q", got)
	}

	phone, err := NewPhoneKey()
	if err != nil {
		t.Fatal(err)
	}
	again, err := ParsePhoneKey(phone.Marshal())
	if err != nil || again.P256dh() != phone.P256dh() || again.Auth() != phone.Auth() {
		t.Fatalf("ParsePhoneKey of Marshal: %v", err)
	}
	pub, secret, err := ParseSubscriptionKeys(phone.P256dh(), phone.Auth())
	if err != nil {
		t.Fatal(err)
	}
	msg := []byte(`{"v":1,"type":"open","id":"7"}`)
	sealed, err := Encrypt(pub, secret, msg)
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range [][]byte{sealed, []byte(base64.StdEncoding.EncodeToString(sealed))} {
		plain, err := Decrypt(again, DecodeBody(in))
		if err != nil || !bytes.Equal(plain, msg) {
			t.Fatalf("Decrypt of Encrypt: %q, %v", plain, err)
		}
	}
	if _, err := Decrypt(k, sealed); err == nil {
		t.Fatal("a push for another phone opened")
	}
}
