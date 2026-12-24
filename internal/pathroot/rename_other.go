//go:build !unix

package pathroot

import "os"

func renameBetween(root *os.Root, from, to string, _ *os.Root, _ string, _ *os.Root, _ string) error {
	return root.Rename(from, to)
}
