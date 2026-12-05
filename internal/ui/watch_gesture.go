package ui

import (
	"math"
	"runtime"
	"time"

	"github.com/egoist/mygo/ui"
)

// gesturePhase is what a finger on the picture is doing.
type gesturePhase uint8

const (
	gestureIdle  gesturePhase = iota // no finger on it
	gesturePress                     // down and still: a tap, or a hold to come
	gestureHold                      // held: the video plays at the boost's rate
	gestureSwipe                     // moving up or down: the episodes follow it
	gestureAside                     // moving across, which does nothing
	gestureBack                      // from the left edge to the right: the page follows it
)

// gestureEvent is what a frame of the finger did, for the player to act on.
type gestureEvent uint8

const (
	gestureNothing   gestureEvent = iota
	gestureTap                    // lifted where it landed, soon
	gestureHoldStart              // held still long enough
	gestureHoldEnd                // lifted, or taken away, after holding
	gestureLock                   // slid down while holding: the boost stays
	gestureUnlock                 // slid down while holding a locked boost
	gestureSwipeEnd               // lifted, or taken away, mid-swipe
	gestureBackEnd                // lifted, or taken away, going back
)

// pictureMoves are what a finger moving on the picture does.
type pictureMoves struct {
	// swipes goes from episode to episode up and down; back closes the
	// page from the left edge, as iOS's pages go back.
	swipes, back bool
}

// edgeBack tells a finger from the left edge goes back: Android's system
// takes that swipe for itself.
var edgeBack = runtime.GOOS != "android"

// edgeReach is how far from the left edge a finger starts going back, as
// UIKit's edge pan.
const edgeReach = 24

const (
	// holdDelay is how long a finger stays still to hold, as UIKit's long
	// press; gestureSlop how far it moves before it no longer taps.
	holdDelay   = 500 * time.Millisecond
	gestureSlop = 10
	// lockSlide is how far a finger holding the picture slides down to lock
	// the boost, or to unlock it once locked.
	lockSlide = 60
	// doubleTap is how soon, and how near, a second tap makes a double tap.
	doubleTap     = 300 * time.Millisecond
	doubleTapNear = 40
)

// pictureGesture follows a finger on the picture, from frame to frame.
type pictureGesture struct {
	phase gesturePhase
	at    time.Time // when it went down
	// x and y are where it went down, on the picture, and dx and dy how
	// far it moved since; lockAt is where dy stood as the hold began, +Inf
	// once it locked or unlocked the boost.
	x, y, dx, dy, lockAt float32
	// tapAt and tapX, tapY are when and where the last tap lifted.
	tapAt      time.Time
	tapX, tapY float32
	// endAt is when the last gesture ended.
	endAt time.Time
}

// step moves the gesture on by a frame: down tells a finger presses the
// picture, at x, y on it as it went down, having moved ddx, ddy since the
// last frame; locked tells the boost is locked, and moves what moving does.
func (g *pictureGesture) step(down bool, x, y, ddx, ddy float32, now time.Time, locked bool, moves pictureMoves) gestureEvent {
	if !down {
		was := g.phase
		g.phase = gestureIdle
		if was != gestureIdle {
			g.endAt = now
		}
		switch was {
		case gesturePress:
			return gestureTap
		case gestureHold:
			return gestureHoldEnd
		case gestureSwipe:
			return gestureSwipeEnd
		case gestureBack:
			return gestureBackEnd
		}
		return gestureNothing
	}
	if g.phase == gestureIdle {
		*g = pictureGesture{phase: gesturePress, at: now, x: x, y: y, tapAt: g.tapAt, tapX: g.tapX, tapY: g.tapY, endAt: g.endAt}
	}
	g.dx += ddx
	g.dy += ddy
	switch g.phase {
	case gesturePress:
		switch {
		case math.Hypot(float64(g.dx), float64(g.dy)) >= gestureSlop:
			across := max(g.dy, -g.dy) < max(g.dx, -g.dx)
			switch {
			case moves.back && across && g.dx > 0 && g.x <= edgeReach:
				g.phase = gestureBack
			case moves.swipes && !across:
				g.phase = gestureSwipe
			default:
				g.phase = gestureAside
			}
		case now.Sub(g.at) >= holdDelay:
			g.phase, g.lockAt = gestureHold, g.dy
			return gestureHoldStart
		}
	case gestureHold:
		if g.dy-g.lockAt >= lockSlide {
			g.lockAt = float32(math.Inf(1)) // once a hold
			return ternary(locked, gestureUnlock, gestureLock)
		}
	}
	return gestureNothing
}

// double tells whether a tap lifting now, at x, y, is the second of a
// double tap, and notes it for the next.
func (g *pictureGesture) double(now time.Time, x, y float32) bool {
	near := math.Hypot(float64(x-g.tapX), float64(y-g.tapY)) < doubleTapNear
	two := !g.tapAt.IsZero() && now.Sub(g.tapAt) < doubleTap && near
	g.tapAt, g.tapX, g.tapY = now, x, y
	if two {
		g.tapAt = time.Time{} // a third tap starts over
	}
	return two
}

// holdingFor is how long the finger has stayed still on the picture, for a
// frame as the hold comes due; 0 when it isn't pressing still.
func (g *pictureGesture) holdingFor(now time.Time) time.Duration {
	if g.phase != gesturePress {
		return 0
	}
	return now.Sub(g.at)
}

// fingerOn reads what a finger did on el this frame, for step: whether it
// presses el, where it went down and how far it moved. A press the system
// took away ends as a lift does.
func fingerOn(el ui.Element, g *pictureGesture) (down bool, x, y, dx, dy float32) {
	_, down = el.PressedButton()
	if el.PressCanceled() {
		down = false
	}
	dx, dy, _ = el.Dragged()
	if down && g.phase == gestureIdle {
		x, y = pointerAt(el)
		// The first frame's move took it from where it landed.
		x, y = x-dx, y-dy
	}
	return down, x, y, dx, dy
}
