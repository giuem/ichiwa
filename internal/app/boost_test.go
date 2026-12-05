package app

import (
	"testing"
	"time"

	"github.com/giuem/ichiwa/internal/source"
)

// ratePlayer is a player that keeps the rate it was last given.
type ratePlayer struct {
	fakePlayer
	rate float64
}

func (p *ratePlayer) SetRate(r float64) { p.rate = r }

func boostWatching(t *testing.T) (*Watching, *ratePlayer) {
	app := &App{Lib: testLibrary(t)}
	app.Lib.Speed = 1.25
	p := &ratePlayer{fakePlayer: fakePlayer{playing: true}, rate: 1.25}
	return &Watching{App: app, Player: p, Detail: &Media{Episodes: make([]source.Episode, 3)}}, p
}

// A finger held on the picture plays it at the boost's rate, and lifting it
// goes back to the speed chosen.
func TestHoldBoost(t *testing.T) {
	w, p := boostWatching(t)
	w.HoldBoost(true)
	if !w.Boost || p.rate != BoostRate {
		t.Fatalf("held: boost %v at %v", w.Boost, p.rate)
	}
	w.HoldBoost(false)
	if w.Boost || p.rate != 1.25 {
		t.Fatalf("lifted: boost %v at %v", w.Boost, p.rate)
	}
	p.playing = false
	w.HoldBoost(true)
	if w.Boost || p.rate != 1.25 {
		t.Fatalf("held on a paused video: boost %v at %v", w.Boost, p.rate)
	}
}

// A locked boost stays as the finger lifts and as the next episode starts,
// until it is unlocked; unlocking under the finger waits for it to lift.
func TestLockedBoost(t *testing.T) {
	w, p := boostWatching(t)
	w.LockBoost(true)
	if w.BoostLocked {
		t.Fatal("locked a boost that wasn't on")
	}
	w.HoldBoost(true)
	w.LockBoost(true)
	w.HoldBoost(false)
	if !w.Boost || !w.BoostLocked || p.rate != BoostRate {
		t.Fatalf("locked and lifted: boost %v, locked %v, at %v", w.Boost, w.BoostLocked, p.rate)
	}
	w.Play(1, 0) // no source: the episode never opens, but the page keeps the boost
	if !w.Boost {
		t.Fatal("the next episode dropped the locked boost")
	}
	w.Player = p
	w.HoldBoost(true)
	w.LockBoost(false)
	if !w.Boost || p.rate != BoostRate {
		t.Fatalf("unlocked under the finger: boost %v at %v", w.Boost, p.rate)
	}
	w.HoldBoost(false)
	if w.Boost || p.rate != 1.25 {
		t.Fatalf("lifted after unlocking: boost %v at %v", w.Boost, p.rate)
	}

	// A tap on the pill unlocks with no finger down.
	w.HoldBoost(true)
	w.LockBoost(true)
	w.HoldBoost(false)
	w.LockBoost(false)
	if w.Boost || p.rate != 1.25 {
		t.Fatalf("unlocked: boost %v at %v", w.Boost, p.rate)
	}
}

// The right arrow let go keeps a boost the finger locked.
func TestHoldRightKeepsLockedBoost(t *testing.T) {
	w, p := boostWatching(t)
	w.HoldBoost(true)
	w.LockBoost(true)
	w.HoldBoost(false)
	now := time.Now()
	w.RightAt = now
	w.HoldRight(true, now.Add(time.Second))
	w.HoldRight(false, now.Add(2*time.Second))
	if !w.Boost || p.rate != BoostRate {
		t.Fatalf("after the right arrow: boost %v at %v", w.Boost, p.rate)
	}
}
