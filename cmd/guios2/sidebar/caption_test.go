package sidebar

import "testing"

func TestDuplicateAndLinkedSessionLabels(t *testing.T) {
	tt, st, _, _ := setup(t, 2)
	data := state(2)
	for i := range data.Sessions {
		data.Sessions[i].Name = "~"
	}
	st.Apply(data)
	tt.Frame()
	if !tt.HasText("~ (2)") || st.Session("s1").Name.Peek() != "~" {
		t.Fatal("duplicate session is ambiguous or renamed")
	}
	data.Sessions[0].Name = "Notes"
	st.Apply(data)
	tt.Frame()
	if tt.HasText("~ (2)") {
		t.Fatal("stale number")
	}
	other := state(3)
	other.Sessions = other.Sessions[2:]
	other.Sessions[0].Name = "Notes"
	st.ApplyHost("Juniper", other)
	tt.Frame()
	if !tt.HasText("Juniper / Notes") {
		t.Fatal(tt.Texts())
	}
}
