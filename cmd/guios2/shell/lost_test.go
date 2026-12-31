package shell

import "testing"

func TestDroppedLinkDoesNotMoveTypingToAnotherMachine(t *testing.T) {
	tt, st, _ := setup(t)
	local := state()
	linked := state()
	linked.Sessions = linked.Sessions[19:]
	local.Sessions = local.Sessions[:1]
	st.Apply(local)
	st.ApplyHost("lab", linked)
	st.Select("s19")
	tt.Frame()
	st.RemoveHost("lab")
	st.Apply(local)
	tt.Frame()
	if st.Selected.Peek() != "" || !tt.HasText("Lost the connection to lab.") {
		t.Fatal("selected a different terminal")
	}
	st.ApplyHost("lab", linked)
	tt.Frame()
	if st.Selected.Peek() != "s19" || tt.HasText("Stop waiting") {
		t.Fatal("did not return to the linked terminal")
	}
	st.RemoveHost("lab")
	tt.Frame()
	if err := tt.Click("Stop waiting"); err != nil {
		t.Fatal(err)
	}
	st.ApplyHost("lab", linked)
	tt.Frame()
	if st.Selected.Peek() != "s0" {
		t.Fatal("reconnect took focus back")
	}
}
