package droid

import "testing"

// TestReadsNotes: the driver counts the questions of the app and its live card
// once each, and leaves out the header of a group and the other apps.
func TestReadsNotes(t *testing.T) {
	line := func(app, key, channel, flags string) string {
		return "    NotificationRecord(0x0f: pkg=" + app + " user=UserHandle{0} id=7 tag=null importance=4 key=" + key + ": Notification(channel=" + channel + " shortcut=null contentView=null vibrate=null sound=null defaults=0 flags=" + flags + " color=0x00000000 vis=PRIVATE))\n"
	}
	dump := "  Notification List:\n" +
		line(pkg, "0|a|7", "questions", "AUTO_CANCEL") +
		line(pkg, "0|a|8", "questions", "GROUP_SUMMARY|AUTO_CANCEL") +
		line(pkg, "0|a|9", "tuios.live.work", "ONGOING_EVENT|PROMOTED_ONGOING") +
		line("com.other", "0|b|7", "questions", "0x0") +
		line(pkg, "0|a|7", "questions", "AUTO_CANCEL")
	questions, live := notes(dump)
	if len(questions) != 1 || len(live) != 1 {
		t.Fatalf("read the questions %q and the live card %q", questions, live)
	}
}
