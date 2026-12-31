package app

import "testing"

func TestLocateReturnsTheSessionThatOpenedThePicker(t *testing.T) {
	var first, second OS
	first.SessionName, second.SessionName = "first", "second"
	reply, _, err := first.locateRemote([]string{"open", "query", ".", "find"})
	if err != nil {
		t.Fatal(err)
	}
	clients := map[string]*OS{"first": &first, "second": &second, "": &second}
	name, _ := reply["session"].(string)
	if name != first.SessionName {
		t.Fatalf("The picker returned session %q.", name)
	}
	_, _, err = clients[name].locateRemote([]string{"end", "query", ""})
	if err != nil || first.locate.running {
		t.Fatalf("The first picker still runs. Error %v.", err)
	}
}
