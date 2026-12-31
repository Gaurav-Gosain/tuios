package main

import (
	"bytes"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestWaitNoticeOnlyForSlowRemoteCommands(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var out bytes.Buffer
		remote := &verbTarget{host: "far"}
		remote.waitNotice(&out, false)()
		defer remote.waitNotice(&out, true)()
		defer (&verbTarget{}).waitNotice(&out, false)()
		stop := remote.waitNotice(&out, false)
		time.Sleep(2 * time.Second)
		if out.Len() != 0 {
			t.Fatal("early notice")
		}
		time.Sleep(5 * time.Second)
		stop()
		if strings.Count(out.String(), "Do not repeat") != 1 {
			t.Fatalf("got %q", out.String())
		}
	})
}
