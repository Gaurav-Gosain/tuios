// Package daemonclient is the client side of the tuios daemon's verb
// protocol: the verb client, the pane stream and the wire types a client
// decodes. It holds nothing of the daemon, so an app that only talks to a
// daemon (the phone app, guios) links this package and not internal/session.
//
// internal/session aliases every type here, so code that names
// session.VerbClient or session.WindowRow keeps working.
package daemonclient
