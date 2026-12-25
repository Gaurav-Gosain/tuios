package session

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"tuios.dev/vt"
)

const (
	mediaNoReader int32 = iota
	mediaLocalReader
	mediaFarReader
)

func mediaReaderFor(cs *connState) int32 {
	cs.mu.Lock()
	far := cs.viaLink || cs.farClient || cs.linkPeer != "" || (cs.machine != "" && cs.machine != localHostLabel())
	cs.mu.Unlock()
	if far {
		return mediaFarReader
	}
	return mediaLocalReader
}

const (
	mediaLinkTTL      = 10 * time.Second
	maxMediaLinksKept = 1024
)

type mediaLink struct {
	path string
	at   time.Time
}

var (
	mediaLinksMu sync.Mutex
	mediaLinks   []mediaLink
	mediaLinkSeq atomic.Uint64
	mediaLinkTag = strconv.Itoa(os.Getpid()) + "-"
)

func noteMediaLink(path string, now time.Time) {
	mediaLinksMu.Lock()
	defer mediaLinksMu.Unlock()
	n := 0
	for _, l := range mediaLinks {
		if now.Sub(l.at) < mediaLinkTTL && len(mediaLinks)-n <= maxMediaLinksKept {
			break
		}
		if err := os.Remove(l.path); err != nil && !os.IsNotExist(err) {
			debugLog("[DEBUG] kitty media link sweep: %v", err)
		}
		n++
	}
	mediaLinks = append(mediaLinks[:copy(mediaLinks, mediaLinks[n:])], mediaLink{path: path, at: now})
}

type fanItem struct {
	cmd   *vt.KittyCommand
	m     *kittyLinkMedium
	head  []byte
	pic   *viewerPicture
	taken bool
}

type mediaFanout struct {
	items map[int]*fanItem
	segs  []gfxSeg
	local int
}

func (p *PTY) fanOutMedia(segs []gfxSeg) *mediaFanout {
	if p.host != "" {
		return nil
	}
	has := false
	for i := range segs {
		if segs[i].file {
			has = true
			break
		}
	}
	if !has {
		return nil
	}
	local, far := 0, 0
	for _, sub := range p.subscribers {
		switch sub.mediaReader.Load() {
		case mediaLocalReader:
			local++
		case mediaFarReader:
			far++
		}
	}
	if far == 0 && local < 2 {
		return nil
	}
	f := &mediaFanout{items: make(map[int]*fanItem), local: local}
	for i := range segs {
		if !segs[i].file {
			continue
		}
		b := segs[i].b
		if !bytes.HasPrefix(b, []byte("\x1b_G")) || !bytes.HasSuffix(b, []byte("\x1b\\")) {
			continue
		}
		body := b[2 : len(b)-2]
		cmd, err := vt.ParseKittyCommand(body[1:])
		if err != nil || cmd == nil || cmd.FilePath == "" || cmd.More {
			continue
		}
		if cmd.Medium == vt.KittyMediumFile && far == 0 {
			continue
		}
		var m *kittyLinkMedium
		if cmd.Medium != vt.KittyMediumFile {
			if m, _ = openKittyLinkMedium(cmd, nil); m == nil && far == 0 {
				continue
			}
		}
		f.items[i] = &fanItem{cmd: cmd, m: m, head: body}
	}
	if len(f.items) == 0 {
		return nil
	}
	return f
}

func (f *mediaFanout) segsFor(sub *ptySubscriber, segs []gfxSeg) []gfxSeg {
	kind := sub.mediaReader.Load()
	if kind == mediaNoReader {
		return segs
	}
	f.segs = append(f.segs[:0], segs...)
	for i, it := range f.items {
		sg := &f.segs[i]
		if sg.end-int64(len(sg.b)) < sub.seen {
			continue
		}
		var b []byte
		if kind == mediaLocalReader && it.cmd.Medium == vt.KittyMediumFile {
			continue
		}
		if kind == mediaLocalReader && !it.taken {
			it.taken = true
			continue
		}
		if kind == mediaLocalReader && it.m != nil {
			b = it.linked()
		}
		if b == nil {
			sg.pic = it.picture()
			sg.pic.ask(sub)
			continue
		}
		sg.span = len(sg.b)
		sg.b = b
	}
	return f.segs
}

func (it *fanItem) picture() *viewerPicture {
	if it.pic == nil {
		it.pic = newViewerPicture(it.cmd, it.head, it.m)
	}
	return it.pic
}

func (f *mediaFanout) finish(p *PTY) (replay []*viewerPicture) {
	var batch []*viewerPicture
	iKeys := make([]int, 0, len(f.items))
	for k := range f.items {
		iKeys = append(iKeys, k)
	}
	slices.Sort(iKeys)
	for _, i := range iKeys {
		it := f.items[i]
		if it.pic == nil {
			if it.m != nil {
				it.m.release(!it.taken)
			}
			continue
		}
		it.pic.spent = it.taken
		if it.cmd.Medium != vt.KittyMediumFile && p.vtDone != nil {
			it.pic.ask(nil)
			replay = append(replay, it.pic)
		}
		batch = append(batch, it.pic)
	}
	if len(batch) > 0 {
		p.queuePictures(batch)
	}
	return replay
}

func (it *fanItem) linked() []byte {
	n := mediaLinkTag + strconv.FormatUint(mediaLinkSeq.Add(1), 36)
	var target, name string
	switch it.cmd.Medium {
	case vt.KittyMediumSharedMemory:
		if runtime.GOOS != "linux" {
			return nil
		}
		base := filepath.Base(it.m.name) + ".tuios" + n
		if len(base) > 250 {
			return nil
		}
		target = "/dev/shm/" + base
		name = base
		if strings.HasPrefix(it.cmd.FilePath, "/") {
			name = "/" + base
		}
	case vt.KittyMediumTempFile:
		target = it.m.name + ".tuios" + n
		if len(filepath.Base(target)) > 250 {
			return nil
		}
		name = target
	default:
		return nil
	}
	if err := os.Link(it.m.name, target); err != nil {
		debugLog("[DEBUG] kitty media fan-out: link: %v", err)
		return nil
	}
	noteMediaLink(target, time.Now())
	keys, _, _ := bytes.Cut(it.head, []byte{';'})
	out := make([]byte, 0, len(keys)+5+base64.StdEncoding.EncodedLen(len(name)))
	out = append(out, "\x1b_"...)
	out = append(out, keys...)
	out = append(out, ';')
	out = base64.StdEncoding.AppendEncode(out, []byte(name))
	return append(out, "\x1b\\"...)
}
