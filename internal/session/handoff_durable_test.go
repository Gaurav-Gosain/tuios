package session

import (
	"strings"
	"testing"
	"time"
)

func TestHandoffPriorNewsGroup(t *testing.T) {
	d, _ := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1})
	e := outboxEntry{Host: "build", To: "lead", Session: "leads", News: &newsRelay{},
		Params: mustJSON(map[string]string{"delivery_id": "first"})}
	for i := range 25 {
		e.News.Facts = append(e.News.Facts, newsFact{Window: newsWorkerID(i), Session: "work", Name: "worker",
			State: AgentStateNone, Ended: "its pane closed", At: time.Now().UnixNano()})
	}
	params, checked := d.currentNews(e)
	if params == nil || checked == nil || len(checked.Facts) != 25 {
		t.Fatal("the reader stranded a group from an earlier writer")
	}
	p := newsParams(t, params)
	if p.DeliveryID != "first" || strings.Count(p.Text, "its pane closed") != 25 || len(p.Text) > agentMsgMaxText {
		t.Fatalf("the reader changed the original group: %v", p)
	}
}
