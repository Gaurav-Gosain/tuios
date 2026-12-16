// Package motion holds animated values as plain data in a model: an exact
// spring, a tween, presence with an exit, and a staggered sequence.
//
// Nothing here owns a timer. A value reports the time of the frame it needs
// next, the host keeps one Clock, and nothing wakes while nothing moves.
// Progress follows the wall clock, so a late frame jumps ahead instead of
// slowing the motion down.
package motion
