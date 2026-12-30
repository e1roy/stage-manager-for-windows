package app

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// The springs the app's own windows move on, each told by its angular
// frequency ω, in radians a second (how fast), and its damping ratio ζ (1
// comes to rest without swinging past, less swings). A spring retargeted on
// the way goes on from where it is, as fast as it goes. What comes in may
// swing a little; what goes out never does, for a bounce on the way out
// looks like a mistake.
var (
	// springFollow is for what finds its place: cards making room, lifting
	// under the pointer and turning as they are dragged. It is unhurried: a
	// card is large, and twice as fast it would cross the strip in a few
	// steps wide apart.
	springFollow = spring(12.6, 0.85)
	// springRetreat brings back what was let go.
	springRetreat = spring(12.6, 1)
	// springEmerge and springSink slide a floating strip in over its
	// display's edge and out again.
	springEmerge = spring(12.6, 0.85)
	springSink   = spring(12.6, 1)
	// springFeedback answers the pointer: hovers and presses.
	springFeedback = spring(32, 1)
)

// fadeEase is the curve of what fades once, in a set time: most of it at
// once, and a long soft end. What the pointer may turn back half-way fades
// on a spring instead (fading).
var fadeEase = ui.CubicBezier(0.16, 1, 0.3, 1)

// fadeOver is the animation of a fade that takes d.
func fadeOver(d time.Duration) ui.Animation {
	return ui.Animation{Duration: d, Ease: fadeEase, NonMotion: true}
}

// spring is the animation on a spring of mass 1, of angular frequency
// omega and damping ratio zeta.
func spring(omega, zeta float64) ui.Animation {
	return ui.Animation{Spring: ui.SpringOptions{Stiffness: omega * omega, Damping: 2 * zeta * omega}}
}

// precise is spring animation a resting within precision of its target.
func precise(a ui.Animation, precision float64) ui.Animation {
	a.Spring.Precision = precision
	return a
}

// fading is spring animation a for what fades: it moves nothing, and runs
// while the desktop asks for less motion, when what moves goes at once.
func fading(a ui.Animation) ui.Animation {
	a = precise(a, 0.004)
	a.NonMotion = true
	return a
}

// glideRate is the angular frequency of the spring windows fly on, times
// how long they fly: 14.4 rad/s over flightTime. What little of the way is
// left by then is taken off along the way (glideAt), so that the flight
// lands where the real window is.
const glideRate = 7.5

// glideLaunch is how fast a window at rest is sent off, as a part of the
// distance times the spring's frequency. From a standstill the first frames
// would hardly move, and coming after the wait for take-off (takeOffDelay)
// that feels like the click was late.
const glideLaunch = 0.6

// arcAcross and arcDown take the place of glideLaunch for a window that
// flies in an arc (settings.ArcFlights): sent off faster across than up or
// down, it bends into its place. Both stay below 1, past which a spring
// swings over where it goes.
const arcAcross, arcDown = 0.9, 0.2

// glide is how far a critically damped spring is through its move at one
// moment. Everything about the windows of a trip moves on the same spring,
// whose motion is linear in where it set off and how fast: solved once a
// frame, it moves them all. It never swings past where a window lands,
// where the real one waits.
type glide struct {
	// left is how much of the way is left, and carry how far, in seconds
	// of it, the speed it set off at has carried it; dLeft and dCarry are
	// how fast these change.
	left, carry, dLeft, dCarry float64
	// launch is the speed a window at rest is sent off at, per unit of its
	// way.
	launch float64
}

// glideAt is the spring p of the way through its time, span.
func glideAt(p float64, span time.Duration) glide {
	if p >= 1 || span <= 0 {
		return glide{}
	}
	w := glideRate / span.Seconds()
	t := max(p, 0) * span.Seconds()
	var g glide
	g.left, g.dLeft = springStep(1, 0, 1, w*w, 2*w, t)
	g.carry, g.dCarry = springStep(0, 1, 1, w*w, 2*w, t)
	g.launch = glideLaunch * w
	// The rest of the way at the end of the time, spread over it, none of
	// it at first: the speed it sets off at stays what it is.
	T := span.Seconds()
	restLeft, _ := springStep(1, 0, 1, w*w, 2*w, T)
	restCarry, _ := springStep(0, 1, 1, w*w, 2*w, T)
	k, dk := t*t/(T*T), 2*t/(T*T)
	g.left, g.dLeft = g.left-restLeft*k, g.dLeft-restLeft*dk
	g.carry, g.dCarry = g.carry-restCarry*k, g.dCarry-restCarry*dk
	return g
}

// eased is how much of the way is behind it, from 0 to 1, for what changes
// along with the move without a speed of its own, as shadows do: with a
// window sent off from rest (launched), or one turned in the air.
func (g glide) eased(launched bool) float64 {
	e := 1 - g.left
	if launched {
		e += g.launch * g.carry
	}
	return e
}

// launch is the speed a window at rest is sent off at, from from to to, on
// a move of span.
func launch(from, to pose, span time.Duration) pose {
	k := glideLaunch * glideRate / span.Seconds()
	return pose{
		x: (to.x - from.x) * k, y: (to.y - from.y) * k, w: (to.w - from.w) * k, h: (to.h - from.h) * k,
		tilt: (to.tilt - from.tilt) * float32(k),
	}
}

// arched is vel, the speed of a window launched, turned to send it off in an
// arc instead of straight.
func arched(vel pose) pose {
	vel.x *= arcAcross / glideLaunch
	vel.y *= arcDown / glideLaunch
	return vel
}

// pose is where a window shows that set off from from, going at vel (a
// pose's worth a second), for to.
func (g glide) pose(from, vel, to pose) pose {
	at := func(f, v, t float64) float64 { return t + (f-t)*g.left + v*g.carry }
	return pose{
		x: at(from.x, vel.x, to.x), y: at(from.y, vel.y, to.y),
		w: at(from.w, vel.w, to.w), h: at(from.h, vel.h, to.h),
		tilt: float32(at(float64(from.tilt), float64(vel.tilt), float64(to.tilt))),
	}
}

// velocity is how fast that window goes, for the next move to go on at.
func (g glide) velocity(from, vel, to pose) pose {
	at := func(f, v, t float64) float64 { return (f-t)*g.dLeft + v*g.dCarry }
	return pose{
		x: at(from.x, vel.x, to.x), y: at(from.y, vel.y, to.y),
		w: at(from.w, vel.w, to.w), h: at(from.h, vel.h, to.h),
		tilt: float32(at(float64(from.tilt), float64(vel.tilt), float64(to.tilt))),
	}
}

// coast is where a window at at, going at vel, comes to a halt by itself
// on the spring of a move of span: heading there it only slows down.
func coast(at, vel pose, span time.Duration) pose {
	k := span.Seconds() / glideRate
	return pose{
		x: at.x + vel.x*k, y: at.y + vel.y*k, w: at.w + vel.w*k, h: at.h + vel.h*k,
		tilt: at.tilt + vel.tilt*float32(k),
	}
}
