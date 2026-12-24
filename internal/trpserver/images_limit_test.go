package trpserver

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"

	"tuios.dev/trp/session"

	"github.com/Gaurav-Gosain/tuios/internal/trplink"
)

func limitAttachment(memory *trplink.Budget, panes ...string) *attachment {
	a := &attachment{cs: &clientSession{s: &Server{cfg: Config{Logf: func(string, ...any) {}}}},
		rings: map[string]*session.OutputRing{}, cuts: map[string]*imageCut{}, views: map[string]*paneView{}}
	a.images.memory = memory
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
		a := limitAttachment(nil, "p")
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

// TestAttachesShareImageMemory: every attach of one key takes its images, its
// references and its half-read images from the memory of the key, leaves room
// for the attach itself, and gives everything back when it ends.
func TestAttachesShareImageMemory(t *testing.T) {
	const limit = 8 << 20
	memory := trplink.NewBudget(limit)
	var all []*attachment
	for i := range 8 {
		a := limitAttachment(memory, "p", "half")
		all = append(all, a)
		for j := range 8 {
			a.cutImages("p", imageCommand("a=T,f=32", byte(8*i+j), 512<<10))
		}
		half := imageCommand("a=T,f=32", 1, 4<<20)
		a.cutImages("half", half[:len(half)-2])
		if used := memory.Used(); used > limit*3/4 {
			t.Fatalf("after %d attaches the images use %d bytes of %d", i+1, used, limit)
		}
	}
	if memory.Used() < limit/4 {
		t.Fatalf("the images use %d bytes, so the test shows no limit", memory.Used())
	}
	for _, a := range all {
		a.images.close()
		a.cutImages("p", imageCommand("a=T,f=32", 200, 64<<10))
	}
	if used := memory.Used(); used != 0 {
		t.Fatalf("%d bytes are still taken after every attach ended", used)
	}
}
