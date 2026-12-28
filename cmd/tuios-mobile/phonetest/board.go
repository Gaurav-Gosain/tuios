package phonetest

import (
	"errors"
	"slices"
	"time"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// AnswerTasks has the machines keep task cards, in every column. It answers
// AnswerStarts too.
func (b *Backend) AnswerTasks() {
	b.AnswerStarts()
	const web, api = "git\x40example.com:me/web.git", "git\x40example.com:me/api.git"
	held := func(window, name, harness string) *dc.TaskHolder {
		return &dc.TaskHolder{Window: window, Name: name, Harness: harness}
	}
	b.Tasks = map[string][]dc.Task{
		"devbox": {
			{ID: "t1", Session: "web", Project: web, Title: "Add a dark mode to the settings page", Stage: dc.StageTodo, StageAt: Ago(5 * time.Hour)},
			{ID: "t2", Session: "api", Project: api, Title: "Write down how the invoices round their sums", Stage: dc.StageTodo, StageAt: Ago(4 * time.Hour)},
			{ID: "t3", Session: "api", Project: api, Title: "Split the billing service", Stage: dc.StageDoing, StageAt: Ago(4 * time.Minute), Holder: held("w4", "billing-split", "claude-code")},
			{ID: "t4", Session: "web", Project: web, Title: "Refresh the login before it ends", Stage: dc.StageDoing, StageAt: Ago(20 * time.Minute), Holder: held("w1", "auth-refresh", "claude-code")},
			{ID: "t5", Session: "api", Project: api, Title: "Fix the upload test that fails now and then", Stage: dc.StageDoing, StageAt: Ago(30 * time.Minute), Holder: held("w3", "flaky-tests", "codex")},
			{ID: "t6", Session: "web", Project: web, Title: "Keep the theme after a reload", Stage: dc.StageReview, StageAt: Ago(18 * time.Minute), Holder: held("w5", "dark-mode", "codex")},
			{ID: "t7", Session: "api", Project: api, Title: "Count retries in the rate limiter", Stage: dc.StageDone, StageAt: Ago(3 * time.Hour)},
			{ID: "t8", Session: "web", Project: web, Title: "Update the packages", Stage: dc.StageDone, StageAt: Ago(26 * time.Hour)},
		},
		"laptop": {
			{ID: "t1", Session: "tuios", Title: "Bring the docs up to date", Stage: dc.StageDoing, StageAt: Ago(time.Minute), Holder: held("w9", "docs-sync", "gemini")},
		},
	}
	find := func(m string, p map[string]any) (*dc.Task, error) {
		list := b.Tasks[m]
		i := slices.IndexFunc(list, func(t dc.Task) bool { return t.ID == p["id"] && t.Session == p["session"] })
		if i < 0 {
			return nil, errors.New("There is no such card.")
		}
		return &list[i], nil
	}
	change := func(fn func(t *dc.Task, p map[string]any)) func(string, map[string]any) (any, error) {
		return func(m string, p map[string]any) (any, error) {
			b.mu.Lock()
			defer b.mu.Unlock()
			t, err := find(m, p)
			if err != nil {
				return nil, err
			}
			holder := ""
			if t.Holder != nil {
				holder = t.Holder.Window
			}
			for name, is := range map[string]any{"if_holder": holder, "if_stage_at": t.StageAt} {
				if want, ok := p[name]; ok && want != is {
					return nil, &dc.VerbCallError{Code: dc.ErrVerbConditionFailed, Message: name + " does not hold", Hint: &dc.VerbHint{Param: name}}
				}
			}
			fn(t, p)
			b.bump(m)
			return *t, nil
		}
	}
	b.On["list-tasks"] = func(m string, _ map[string]any) (any, error) {
		b.mu.Lock()
		defer b.mu.Unlock()
		return fields{"tasks": slices.Clone(b.Tasks[m])}, nil
	}
	b.On["get-task"] = func(m string, p map[string]any) (any, error) {
		b.mu.Lock()
		defer b.mu.Unlock()
		t, err := find(m, p)
		if err != nil {
			return nil, err
		}
		return struct {
			dc.Task
			Prompt string `json:"prompt"`
		}{*t, t.Preview}, nil
	}
	b.On["set-task-stage"] = change(func(t *dc.Task, p map[string]any) { t.Stage, t.StageAt = p["stage"].(string), Now.UnixNano() })
	b.On["finish-task"] = change(func(t *dc.Task, _ map[string]any) { t.Stage, t.StageAt = dc.StageDone, Now.UnixNano() })
	b.On["release-task"] = change(func(t *dc.Task, _ map[string]any) { t.Holder = nil })
	b.On["claim-task"] = change(func(t *dc.Task, p map[string]any) {
		if t.Holder = held(p["window"].(string), "", ""); t.Stage == dc.StageTodo || t.Stage == dc.StagePlan {
			t.Stage = dc.StageDoing
		}
	})
	b.On["block-task"] = change(func(t *dc.Task, p map[string]any) {
		if t.Blocked = nil; p["clear"] != true {
			t.Blocked = &dc.TaskBlock{Reason: p["reason"].(string)}
		}
	})
	b.On["add-task"] = func(m string, p map[string]any) (any, error) {
		b.mu.Lock()
		defer b.mu.Unlock()
		text, _ := p["prompt"].(string)
		b.Tasks[m] = append(b.Tasks[m], dc.Task{ID: "n" + p["title"].(string), Session: p["session"].(string), Title: p["title"].(string), Preview: text, Stage: dc.StageTodo, StageAt: Now.UnixNano()})
		return nil, nil
	}
	b.On["remove-task"] = func(m string, p map[string]any) (any, error) {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.Tasks[m] = slices.DeleteFunc(b.Tasks[m], func(t dc.Task) bool { return t.ID == p["id"] && t.Session == p["session"] })
		return nil, nil
	}
	start := b.On["start-agent"]
	b.On["start-agent"] = func(m string, p map[string]any) (any, error) {
		got, err := start(m, p)
		if id, ok := p["task"]; ok && err == nil {
			_, err = b.On["claim-task"](m, map[string]any{"id": id, "session": p["task_session"], "window": "w20"})
		}
		return got, err
	}
}

// AddTeam has auth-refresh lead two of the other agents of devbox.
func (b *Backend) AddTeam() {
	for i := range b.Machines[0].State.Agents {
		if ag := &b.Machines[0].State.Agents[i]; ag.Window == "w4" || ag.Window == "w5" {
			ag.Parent = &dc.AgentParent{PaneRef: dc.PaneRef{Window: "w1"}}
		}
	}
}

// ChangeTask changes a card on machine m, as another client does.
func (b *Backend) ChangeTask(m, id string, fn func(*dc.Task)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := range b.Tasks[m] {
		if b.Tasks[m][i].ID == id {
			fn(&b.Tasks[m][i])
		}
	}
	b.bump(m)
}

func (b *Backend) bump(m string) {
	for i := range b.Machines {
		if b.Machines[i].Name == m {
			b.Machines[i].State.Tasked++
		}
	}
}
