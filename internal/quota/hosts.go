package quota

import (
	"encoding/json"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/invisible"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

const maxText = 80

type Request struct {
	Host string
	Read func() (json.RawMessage, error)
}

type Result struct {
	Quota          []Reading `json:"quota"`
	RefreshSeconds int64     `json:"quota_refresh_seconds"`
	Err            error     `json:"-"`
}

func (r *Reading) clean() {
	texts := []*string{&r.Harness, &r.Model}
	for _, w := range []*Window{r.Week, r.Short} {
		if w != nil {
			texts = append(texts, &w.Reset, &w.LastsUntil)
		}
	}
	for _, s := range texts {
		*s, _ = invisible.Line(*s, maxText)
	}
}

// Fetch keeps request order and takes the host name from the caller. Every
// reading passes here, so it takes out what a terminal would act on.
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
				r.Quota[j].clean()
				r.Quota[j].Host = req.Host
				r.Quota[j] = r.Quota[j].Current(time.Now())
			}
		})
	}
	wg.Wait()
	return out
}
