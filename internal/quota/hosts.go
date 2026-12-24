package quota

import (
	"encoding/json"
	"sync"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

type Request struct {
	Host string
	Read func() (json.RawMessage, error)
}

type Result struct {
	Quota          []Reading `json:"quota"`
	RefreshSeconds int64     `json:"quota_refresh_seconds"`
	Err            error     `json:"-"`
}

// Fetch keeps request order and takes the host name from the caller.
func Fetch(requests []Request) []Result {
	out := make([]Result, len(requests))
	var wg sync.WaitGroup
	for i, req := range requests {
		wg.Go(func() {
			raw, err := req.Read()
			r := &out[i]
			if err == nil {
				err = jsonx.Unmarshal(raw, r)
			}
			r.Err = err
			for j := range r.Quota {
				r.Quota[j].Host = req.Host
			}
		})
	}
	wg.Wait()
	return out
}
