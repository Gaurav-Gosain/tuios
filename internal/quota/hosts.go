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
			received := time.Now()
			r := &out[i]
			var reply struct {
				Quota []struct {
					Reading
					Age *int64 `json:"age_seconds"`
				} `json:"quota"`
				RefreshSeconds int64 `json:"quota_refresh_seconds"`
			}
			if err == nil {
				err = jsonx.Unmarshal(raw, &reply)
			}
			if err != nil {
				r.Err = err
				return
			}
			r.RefreshSeconds = reply.RefreshSeconds
			for _, item := range reply.Quota {
				row := item.Reading
				row.clean()
				row.Host = req.Host
				if item.Age != nil && *item.Age >= 0 && *item.Age <= int64((1<<63-1)/time.Second) {
					row.localAt = received.Add(-time.Duration(*item.Age) * time.Second)
				}
				r.Quota = append(r.Quota, row)
			}
		})
	}
	wg.Wait()
	now := time.Now()
	for _, result := range out {
		for j, row := range result.Quota {
			result.Quota[j] = row.Current(now)
		}
	}
	return out
}
