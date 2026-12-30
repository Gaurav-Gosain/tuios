package session

import (
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func TestNewsGroupsRoutineFinishes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var table agentEndTable
		var batches []*leadBatch
		lead := newsLead{ref: PaneRef{Window: "lead"}}
		table.tell = func(l newsLead, alarm uint64) {
			b, _ := table.take(l.key(), alarm)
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
		table.tell = func(l newsLead, alarm uint64) {
			b, reads := table.take(l.key(), alarm)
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
		if b, _ := table.take(lead.key(), 0); b != nil {
			b.stop()
		}
	})
}

func TestNewsReadEndsBeforeHold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var table agentEndTable
		lead := newsLead{ref: PaneRef{Window: "lead"}}
		r := &leadRead{reader: lead.reader()}
		delivered := false
		table.tell = func(l newsLead, alarm uint64) {
			b, reads := table.take(l.key(), alarm)
			if len(reads) > 0 {
				table.endRead(r, time.Now(), nil)
				table.add(l, time.Now(), nil, childNews{window: "other", finished: true})
				table.hold(l, b.news[0], r)
				return
			}
			delivered = b.newsAt("limit") >= 0
		}
		table.openRead(r)
		table.add(lead, time.Now(), nil, childNews{window: "limit"})
		time.Sleep(7 * time.Second)
		synctest.Wait()
		if !delivered {
			t.Error("the previous read held a limit behind a finish")
		}
		table.take(lead.key(), 0)
	})
}

func TestNewsLateTimerLeavesNextBatchAlone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var table agentEndTable
		lead := newsLead{ref: PaneRef{Window: "lead"}}
		release := make(chan struct{})
		first := true
		var mu sync.Mutex
		var delivered []string
		told := func() []string {
			mu.Lock()
			defer mu.Unlock()
			return slices.Clone(delivered)
		}
		table.tell = func(l newsLead, alarm uint64) {
			if first {
				first = false
				<-release
			}
			b, _ := table.take(l.key(), alarm)
			if b != nil {
				mu.Lock()
				delivered = append(delivered, b.news[0].window)
				mu.Unlock()
			}
		}
		table.add(lead, time.Now(), nil, childNews{window: "a", finished: true})
		time.Sleep(time.Minute + time.Second)
		synctest.Wait()
		table.add(lead, time.Now(), nil, childNews{window: "a", finished: true})
		synctest.Wait()
		table.add(lead, time.Now(), nil, childNews{window: "b", finished: true})
		close(release)
		synctest.Wait()
		if got := told(); len(got) != 1 || got[0] != "a" {
			t.Errorf("old timer took a new batch: %v", got)
		}
		time.Sleep(time.Minute + time.Second)
		synctest.Wait()
		if got := told(); len(got) != 2 || got[1] != "b" {
			t.Errorf("missing second batch: %v", got)
		}
	})
}

func TestNewsRetryJoinsRoutineFinish(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var table agentEndTable
		var batch *leadBatch
		lead := newsLead{ref: PaneRef{Window: "lead"}, host: "home"}
		table.tell = func(l newsLead, alarm uint64) {
			batch, _ = table.take(l.key(), alarm)
		}
		table.add(lead, time.Now(), nil, childNews{window: "finished", finished: true})
		table.retryNews(lead, &newsRelay{Facts: []newsFact{{Window: "failed", State: AgentStateErrored}}})
		time.Sleep(newsGather + time.Millisecond)
		synctest.Wait()
		if batch == nil || len(batch.news) != 2 || !batch.urgent {
			t.Fatal("the failure waited for the routine finish")
		}
	})
}

func TestNewsRetryKeepsEarlierAlarm(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var table agentEndTable
		var batch *leadBatch
		lead := newsLead{ref: PaneRef{Window: "lead"}, host: "home"}
		table.tell = func(l newsLead, alarm uint64) {
			batch, _ = table.take(l.key(), alarm)
		}
		table.add(lead, time.Now(), nil, childNews{window: "question"})
		time.Sleep(newsGather - time.Second)
		table.retryNews(lead, &newsRelay{Facts: []newsFact{{Window: "failed", State: AgentStateErrored}}})
		time.Sleep(time.Second + time.Millisecond)
		synctest.Wait()
		if batch == nil || len(batch.news) != 2 {
			t.Fatal("the retry delayed the first question")
		}
	})
}
