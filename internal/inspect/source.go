package inspect

import "context"

// Source is where a tree comes from: the chrome of the attached client, or
// an app in a pane.
type Source interface {
	// Name says what the source is, such as "chrome" or "pane 4ebed147".
	Name() string
	// Tree reads the tree now.
	Tree(ctx context.Context) (Tree, error)
	// Watch waits until the tree's hash is no longer hash and returns the
	// new tree. It may return the same tree when it waited a long time.
	Watch(ctx context.Context, hash string) (Tree, error)
	// Act runs an action on the node with the id: press, focus, select,
	// fill, type or toggle. Args are the value for select, fill and type.
	Act(ctx context.Context, id, action string, args []string) error
	// Pick waits for a click on the screen and returns the tree and the id
	// of the node under the click.
	Pick(ctx context.Context) (Tree, string, error)
	// Outline marks the node on the screen. Nil takes the mark away.
	Outline(ctx context.Context, n *Node) error
}
