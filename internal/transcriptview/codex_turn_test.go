package transcriptview

import "testing"

func TestCodexEndBelongsToItsTurn(t *testing.T) {
	start := func(id string) rec { return codexItemRec("event_msg", rec{"type": "task_started", "turn_id": id}) }
	end := func(id, answer string) rec {
		return codexItemRec("event_msg", rec{"type": "task_complete", "turn_id": id, "last_agent_message": answer})
	}
	a, b := start("a"), start("b")
	lateText := codexSays("assistant", "final_answer", "One")
	lateText["turn_id"] = "a"
	qa, qb := codexSays("user", "", "First"), codexSays("user", "", "Second")
	ea, eb := end("a", "One"), end("b", "Two")
	stop := codexItemRec("event_msg", rec{"type": "turn_aborted", "turn_id": "a"})
	for name, tc := range map[string]struct {
		recs          []rec
		ends, answers []string
	}{
		"missing both IDs":         {[]rec{start(""), qa, end("", "One")}, []string{""}, []string{""}},
		"wrong text":               {[]rec{b, qb, lateText, end("b", "")}, []string{EndNoMessage}, []string{""}},
		"missing completion ID":    {[]rec{a, qa, end("", "One")}, []string{""}, []string{""}},
		"duplicate":                {[]rec{a, qa, ea, ea}, []string{EndAnswered}, []string{"One"}},
		"late":                     {[]rec{a, qa, b, qb, ea, eb}, []string{EndUnsure, EndAnswered}, []string{"", "Two"}},
		"repeated while B is open": {[]rec{a, qa, ea, b, qb, ea}, []string{EndAnswered, ""}, []string{"One", ""}},
		"wrong abort":              {[]rec{b, qb, stop, eb}, []string{EndAnswered}, []string{"Two"}},
		"after abort":              {[]rec{a, qa, stop, ea}, []string{EndStopped}, []string{""}},
		"abort takes precedence":   {[]rec{a, qa, ea, stop}, []string{EndStopped}, []string{""}},
	} {
		t.Run(name, func(t *testing.T) {
			qs, _, err := ReadQuestions(recordFile(t, tc.recs...), Options{Format: FormatCodex}, all)
			if err != nil || len(qs) != len(tc.ends) {
				t.Fatalf("got %+v, %v", qs, err)
			}
			for i, q := range qs {
				if q.End != tc.ends[i] || q.Answer != tc.answers[i] {
					t.Errorf("turn %d gives %+v", i, q)
				}
			}
		})
	}
}

func TestCodexNeedsARecordedStart(t *testing.T) {
	q := codexSays("user", "", "Count")
	final := codexSays("assistant", "final_answer", "Five")
	stop := codexItemRec("event_msg", rec{"type": "turn_aborted", "turn_id": "a"})
	end := codexItemRec("event_msg", rec{"type": "task_complete", "turn_id": "a", "last_agent_message": "Five"})
	for name, tc := range map[string]struct {
		recs []rec
		end  string
	}{
		"final":           {[]rec{q, final}, EndUnsure},
		"aborted":         {[]rec{q, final, stop}, EndStopped},
		"no phase":        {[]rec{q, codexSays("assistant", "", "Five"), codexSays("user", "", "Next")}, EndUnsure},
		"completion only": {[]rec{q, final, end}, EndUnsure},
	} {
		t.Run(name, func(t *testing.T) {
			qs, _, err := ReadQuestions(recordFile(t, tc.recs...), Options{Format: FormatCodex}, all)
			if err != nil || len(qs) == 0 || qs[0].End != tc.end || qs[0].Answer != "" || !qs[0].Unsure {
				t.Errorf("got %+v, %v", qs, err)
			}
		})
	}
}
