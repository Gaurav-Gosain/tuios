package session

import (
	"runtime"
	"testing"

	"tuios.dev/vt"
)

func TestTimeMarksWithoutAWindowReadTheFocusedPane(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the panes here are POSIX programs")
	}
	d, sp := startTestDaemon(t)
	sess, err := d.manager.CreateSession("work", &SessionConfig{}, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	at := map[string]float64{"build": 1000, "notes": 2000}
	ids := map[string]string{}
	for _, name := range []string{"build", "notes"} {
		win, err := sess.AddDaemonWindowWith(NewWindowOptions{Title: name, Command: []string{"cat"}, Focus: true}, nil)
		if err != nil {
			t.Fatal(err)
		}
		sess.GetPTY(win.PTYID).addTimeMark(vt.MarkerPromptStart, int64(at[name]))
		ids[name] = win.ID
	}
	c := dialVerb(t, sp)
	read := func(params map[string]any) float64 {
		t.Helper()
		marks, _ := result(t, callVerb(t, c, "time-marks", params))["marks"].([]any)
		if len(marks) != 1 {
			t.Fatalf("time-marks %v: %d marks, want 1", params, len(marks))
		}
		got, _ := marks[0].(map[string]any)["at"].(float64)
		return got
	}
	for _, focused := range []string{"notes", "build"} {
		result(t, callVerb(t, c, "focus-window", map[string]any{"session": "work", "window": ids[focused]}))
		for _, params := range []map[string]any{
			{"session": "work"},
			{"session": "work", "window": ""},
		} {
			if got := read(params); got != at[focused] {
				t.Errorf("time-marks %v with %s focused: the mark of %v, want %v", params, focused, got, at[focused])
			}
		}
		for name, id := range ids {
			if got := read(map[string]any{"session": "work", "window": id}); got != at[name] {
				t.Errorf("time-marks of %s with %s focused: the mark of %v, want %v", name, focused, got, at[name])
			}
		}
	}
}
