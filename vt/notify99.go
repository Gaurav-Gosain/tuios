package vt

import (
	"encoding/base64"
	"strings"
)

const kittyNotifyQueryReply = "p=title,body:o=always"

const (
	maxKittyNotifyPending = 8
	maxKittyNotifyText    = 8 << 10
)

type kittyNotes struct {
	pending []kittyNote
}

type kittyNote struct {
	id          string
	title, body strings.Builder
}

func (k *kittyNotes) handle(data []byte) (reply, title, body string, show bool) {
	parts := strings.SplitN(string(data), ";", 3)
	if len(parts) < 2 {
		return "", "", "", false
	}
	payload := ""
	if len(parts) == 3 {
		payload = parts[2]
	}
	id, kind, done, encoded := "", "title", true, false
	for kv := range strings.SplitSeq(parts[1], ":") {
		key, v, ok := strings.Cut(kv, "=")
		if !ok || len(key) != 1 {
			continue
		}
		switch key {
		case "i":
			id = kittyNotifyID(v)
		case "p":
			kind = v
		case "d":
			done = v != "0"
		case "e":
			encoded = v == "1"
		}
	}
	switch kind {
	case "?":
		return "99;i=" + id + ":p=?;" + kittyNotifyQueryReply, "", "", false
	case "alive", "close":
		return "", "", "", false
	}
	note := k.note(id)
	if kind == "title" || kind == "body" {
		text := payload
		if encoded {
			text = decodeKittyNotifyText(payload)
		}
		text = StripControls(text)
		dst := &note.title
		if kind == "body" {
			dst = &note.body
		}
		if dst.Len()+len(text) <= maxKittyNotifyText {
			dst.WriteString(text)
		}
	}
	if !done {
		return "", "", "", false
	}
	title, body = note.title.String(), note.body.String()
	k.drop(id)
	return "", title, body, title != "" || body != ""
}

func (k *kittyNotes) note(id string) *kittyNote {
	for i := range k.pending {
		if k.pending[i].id == id {
			return &k.pending[i]
		}
	}
	if len(k.pending) >= maxKittyNotifyPending {
		k.pending = k.pending[1:]
	}
	k.pending = append(k.pending, kittyNote{id: id})
	return &k.pending[len(k.pending)-1]
}

func (k *kittyNotes) drop(id string) {
	for i := range k.pending {
		if k.pending[i].id == id {
			k.pending = append(k.pending[:i], k.pending[i+1:]...)
			return
		}
	}
}

func (k *kittyNotes) reset() { k.pending = nil }

func kittyNotifyID(v string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '_', r == '-', r == '+', r == '.':
			return r
		}
		return -1
	}, v)
}

func decodeKittyNotifyText(p string) string {
	enc := base64.RawStdEncoding
	if strings.HasSuffix(p, "=") {
		enc = base64.StdEncoding
	}
	b, err := enc.DecodeString(p)
	if err != nil {
		return ""
	}
	return string(b)
}
