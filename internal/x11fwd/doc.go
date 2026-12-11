// Package x11fwd forwards X11 connections over a byte-stream carrier, the
// way ssh -X and ssh -Y do.
//
// The far side (where the program runs) listens on a loopback TCP display,
// 127.0.0.1:6000+N, and writes a private Xauthority file that holds a fake
// cookie. Each connection to that display becomes a stream back to the hub.
// The hub (where the person sits) checks the fake cookie, swaps in the real
// one, and connects to its own X server. The real cookie never leaves the hub.
//
// Nothing here knows about ssh or the federation mux. A carrier gives the far
// side a function that opens a stream to the hub, and hands each stream the
// hub accepts to Hub.Serve.
package x11fwd
