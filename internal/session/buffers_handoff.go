package session

import (
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/pastebuf"
)

type handoffBuffers struct {
	Next int             `json:"next,omitempty"`
	List []handoffBuffer `json:"list,omitempty"`
}

type handoffBuffer struct {
	Name      string    `json:"name"`
	Data      []byte    `json:"data"`
	Created   time.Time `json:"created"`
	Version   uint64    `json:"version"`
	Automatic bool      `json:"automatic,omitempty"`
	Pane      string    `json:"pane,omitempty"`
}

func (d *Daemon) handoffBuffers() handoffBuffers {
	bufs, next := d.bufferStore().State()
	out := handoffBuffers{Next: next}
	for _, b := range bufs {
		out.List = append(out.List, handoffBuffer{
			Name: b.Name, Data: []byte(b.Data), Created: b.Created, Version: b.Version, Automatic: b.Automatic, Pane: b.Owner.Pane,
		})
	}
	return out
}

func (d *Daemon) restoreBuffers(in handoffBuffers) {
	bufs := make([]pastebuf.Buffer, len(in.List))
	for i, b := range in.List {
		bufs[i] = pastebuf.Buffer{
			Name: b.Name, Data: string(b.Data), Created: b.Created, Version: b.Version, Automatic: b.Automatic, Owner: pastebuf.Owner{Pane: b.Pane},
		}
	}
	d.bufferStore().Restore(bufs, in.Next)
}
