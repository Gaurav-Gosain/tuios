package session

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestNewsGroupsRoutineFinishes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var table agentEndTable
		var batches []*leadBatch
		lead := newsLead{ref: PaneRef{Window: "lead"}}
		table.tell = func(l newsLead, _ bool) {
			b, _ := table.take(l.key())
			batches = append(batches, b)
		}
		finish := func(id string) {
			table.add(lead, time.Now(), nil, childNews{window: id, finished: true})
		}
		finish("first")
		time.Sleep(12 * time.Second)
		finish("second")
		time.Sleep(42 * time.Second)
		finish("third")
		time.Sleep(7 * time.Second)
		synctest.Wait()
		if len(batches) != 1 || len(batches[0].news) != 3 {
			t.Errorf("want all three finishes in one minute, got %d batches", len(batches))
		}
		table.add(lead, time.Now(), nil, childNews{window: "limit"})
		finish("fourth")
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if len(batches) != 2 || len(batches[1].news) != 2 {
			t.Errorf("urgent news waited for routine news, got %d batches", len(batches))
		}
	})
}
