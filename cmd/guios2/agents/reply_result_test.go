package agents

import (
	"errors"
	"testing"
)

func TestReplyResultFollowsSelectedAgent(t *testing.T) {
	c := New("Local", nil)
	defer c.Close()
	r := Row{Key: "a", Name: "Cache"}
	c.Selected.Set(r.Key)
	c.StatusText.Set("Sent answer to Cache.")
	c.StatusErr.Set(true)
	c.replyResult(r, "Check", nil, nil)
	if c.StatusErr.Peek() || c.StatusText.Peek() != "Queued reply for Cache." {
		t.Fatal("stale answer")
	}
	fail := errors.New("offline")
	c.replyResult(r, "Check", []string{"tiles"}, fail)
	if !c.StatusErr.Peek() || c.ReplyText.Peek() != "Check" || len(c.Attachments.Peek()) != 1 {
		t.Fatal("lost draft")
	}
	c.Attachments.Set(nil)
	c.ReplyText.Set("New")
	c.replyResult(r, "Old", nil, fail)
	if c.ReplyText.Peek() != "New" {
		t.Fatal("overwrote next draft")
	}
	c.Selected.Set("b")
	c.StatusText.Set("")
	c.ReplyText.Set("")
	c.replyResult(r, "Check", nil, fail)
	if c.StatusText.Peek() != "" || c.ReplyText.Peek() != "" {
		t.Fatal("wrong conversation")
	}
}

func TestReplyOnDroppedLinkKeepsDraft(t *testing.T) {
	c := New("Local", nil)
	defer c.Close()
	c.Rows.Set([]Row{{Host: "away", Key: "b", Name: "Cache"}})
	c.Selected.Set("b")
	c.ReplyText.Set("Test the cache")
	var got error
	c.SendReply(func(err error) { got = err })
	if got == nil || !c.StatusErr.Peek() || c.ReplyText.Peek() != "Test the cache" {
		t.Fatal("no failure or draft")
	}
}

func TestReplyOrder(t *testing.T) {
	post := make(chan func(), 2)
	c := New("Local", func(f func()) { post <- f })
	defer c.Close()
	first := make(chan struct{})
	var sent, reported string
	c.queueReply(func() error { <-first; sent += "1"; return errors.New("blocked") }, func(err error) {
		if err != nil {
			reported += "1"
		}
	})
	c.queueReply(func() error { sent += "2"; return nil }, func(err error) {
		if err == nil {
			reported += "2"
		}
	})
	close(first)
	(<-post)()
	if !c.Sending.Peek() || reported != "1" {
		t.Fatal("second reply lost")
	}
	(<-post)()
	if c.Sending.Peek() || sent != "12" || reported != "12" || c.replyTail != nil {
		t.Fatal(sent, reported)
	}
}
