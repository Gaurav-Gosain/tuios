package session

import (
	"strings"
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

func TestNewsKeepsUrgentLines(t *testing.T) {
	lines := make([]newsLine, newsLinesMax+1)
	for i := range lines {
		lines[i] = newsLine{name: "worker", text: "finished its turn.", finished: true}
	}
	lines = append(lines, newsLine{name: "limited", text: "stopped on its usage limit."}, newsLine{name: "remote", text: "waits on an approval. The person answers it."})
	_, body := formatNews(lines, nil, time.Now())
	if !strings.Contains(body, "usage limit") || !strings.Contains(body, "The person answers it.") {
		t.Error("an urgent line was lost behind routine finishes")
	}
}

func TestNewsAfterUnansweredRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var table agentEndTable
		lead := newsLead{ref: PaneRef{Window: "lead"}}
		r := &leadRead{reader: lead.reader(), covers: func(string, AgentState) bool { return true }}
		got := false
		table.tell = func(l newsLead, _ bool) {
			b, reads := table.take(l.key())
			if len(reads) > 0 {
				table.hold(l, b.news[0], r)
				return
			}
			got = b.newsAt("limited") >= 0
		}
		table.openRead(r)
		table.add(lead, time.Now(), nil, childNews{window: "limited"})
		time.Sleep(4 * time.Second)
		table.add(lead, time.Now(), nil, childNews{window: "finished", finished: true})
		time.Sleep(time.Second)
		table.endRead(r, time.Now(), nil)
		time.Sleep(4 * time.Second)
		synctest.Wait()
		if !got {
			t.Error("a routine finish delayed a held limit")
		}
		if b, _ := table.take(lead.key()); b != nil {
			b.stop()
		}
	})
}
