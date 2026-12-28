package main

import (
	"log"
	"time"
)

type presence struct {
	awake func() (release func())
	busy  func() bool
	tell  func(away bool)
	after func(d time.Duration, fn func()) (stop func())
	now   func() time.Time

	settle, keep, most time.Duration

	away    bool
	left    time.Time
	release func()
	since   time.Time
	settles func()
	rests   func()
}

func newPresence(awake func() func(), busy func() bool, tell func(bool), after func(time.Duration, func()) func()) *presence {
	return &presence{awake: awake, busy: busy, tell: tell, after: after, now: time.Now, settle: time.Second, keep: pauseAfter + 2*time.Second, most: 20 * time.Second}
}

func (p *presence) leaves() {
	if p.settles != nil {
		p.settles()
		p.settles = nil
		log.Printf("presence: the app was active for a moment only")
	}
	if p.release == nil || p.now().Sub(p.since) > p.most {
		p.sleep()
		p.release, p.since = p.awake(), p.now()
		p.rest()
	}
	if p.away {
		return
	}
	p.away, p.left = true, p.now()
	log.Printf("presence: away")
	p.tell(true)
}

func (p *presence) comes() {
	if !p.away || p.settles != nil {
		return
	}
	if p.now().Sub(p.left) > p.most {
		p.back()
		return
	}
	p.settles = p.after(p.settle, p.back)
}

func (p *presence) back() {
	p.settles, p.away = nil, false
	log.Printf("presence: back")
	p.sleep()
	p.tell(false)
}

func (p *presence) rest() {
	p.rests = p.after(p.keep/4, func() {
		held := p.now().Sub(p.since)
		if held >= p.keep && !p.busy() || held > 2*p.most {
			p.sleep()
			return
		}
		log.Printf("presence: awake for %d s", int(held.Seconds()))
		p.rest()
	})
}

func (p *presence) sleep() {
	if p.release == nil {
		return
	}
	p.rests()
	p.release()
	p.release = nil
}
