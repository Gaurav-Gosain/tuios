package trpserver

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"

	"tuios.dev/trp/session"
)

func limitAttachment(panes ...string) *attachment {
	a := &attachment{cs: &clientSession{s: &Server{cfg: Config{Logf: func(string, ...any) {}}}},
		rings: map[string]*session.OutputRing{}, cuts: map[string]*imageCut{}, views: map[string]*paneView{}}
	for _, p := range panes {
		r := session.NewOutputRing(256 << 10)
		r.Dropped = a.images.drop
		a.rings[p] = r
	}
	return a
}

func imageCommand(keys string, shade byte, size int) []byte {
	img := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{shade}, size))
	return []byte("\x1b_G" + keys + ";" + img + "\x1b\\")
}

// TestImageKeysAreBounded: the server keeps the keys of each image a pane
// prints. A long value or an unknown key must not make them large.
func TestImageKeysAreBounded(t *testing.T) {
	long := strings.Repeat("A", 1<<20)
	for ctrl, want := range map[string]string{
		"a=T,f=32,s=64,v=32,c=8,r=2,q=2": "a=T,f=32,s=64,v=32,c=8,r=2,q=2",
		"a=T,z=-2147483648,i=4294967295": "a=T,z=-2147483648,i=4294967295",
		"a=t,name=" + long + ",f=100":    "a=t,f=100",
		"a=t,i=1,i=2,f=100,m=1":          "a=t,i=2,f=100",
	} {
		if keys, _, ok := transmitKeys(ctrl); !ok || keys != want {
			t.Errorf("%.40q gave keys %.60q (%v), want %q", ctrl, keys, ok, want)
		}
	}
	if keys, _, ok := transmitKeys("a=t,x=" + long); ok {
		t.Errorf("a value of 1 MiB was kept in %d bytes of keys", len(keys))
	}
	if keys, _, _ := transmitKeys("a=t," + strings.Repeat("x=1,", 1<<18)); len(keys) > 64 {
		t.Errorf("one key given again and again was kept in %d bytes", len(keys))
	}
}

// TestRepeatedImageKeepsFewReferences: a pane that prints one image again and
// again adds a reference each time, and the bytes of the image only once. The
// references must have a limit of their own, also with no text between them.
func TestRepeatedImageKeepsFewReferences(t *testing.T) {
	for _, text := range []string{"", "\x1b[u"} {
		a := limitAttachment("p")
		apc := append(imageCommand("a=T,f=32,s=64,v=64", 7, MinImage), text...)
		most := 0
		for range MaxPaneImages + MaxPaneImages/2 {
			a.cutImages("p", apc)
			most = max(most, a.images.refs("p"))
		}
		if most > MaxPaneImages {
			t.Errorf("text %q: the pane holds %d references, want at most %d", text, most, MaxPaneImages)
		}
		if a.images.refs("p") == 0 {
			t.Errorf("text %q: the newest image is not held", text)
		}
	}
}
