package app

import (
	"slices"
	"sort"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/pathroot"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

type fileListing struct {
	Dir     string
	Entries []fileEntry
	Capped  bool
	Err     string
	Spoofed bool
}

func (l *fileListing) sameAs(o *fileListing) bool {
	return l.Dir == o.Dir && l.Err == o.Err && l.Capped == o.Capped &&
		l.Spoofed == o.Spoofed && slices.Equal(l.Entries, o.Entries)
}

func readListing(client *session.TUIClient, host, origin, dir string, pinned bool, pgid int, wasSpoofed bool) fileListing {
	if client != nil {
		listing, err := client.ReadDir(origin, dir, fileViewMaxEntries, pinned)
		switch {
		case err == nil && listing.Err != "":
			return fileListing{Dir: dir, Err: listing.Err, Spoofed: wasSpoofed || listing.Spoofed}
		case err == nil:
			entries := make([]fileEntry, 0, len(listing.Entries))
			for _, e := range listing.Entries {
				entries = append(entries, fileEntry{
					Name: e.Name, Dir: e.IsDir, Icon: fileIconFor(e.Name, e.IsDir),
				})
			}
			return fileListing{
				Dir: dir, Entries: entries,
				Capped: listing.Capped, Spoofed: wasSpoofed || listing.Spoofed,
			}
		case host != "":
			return fileListing{Dir: dir, Err: "That machine could not list it."}
		}
	}
	spoofed := wasSpoofed || cwdIsSpoofed(pgid, dir)
	return readLocalListing(dir, fileViewMaxEntries, spoofed)
}

func readLocalListing(dir string, limit int, spoofed bool) fileListing {
	items, capped, err := readDirFunc(pathroot.ExpandHome(dir), limit)
	if err != nil {
		return fileListing{Dir: dir, Err: session.DirReadError(err), Spoofed: spoofed}
	}
	entries := make([]fileEntry, 0, len(items))
	for _, it := range items {
		dir := it.IsDir()
		entries = append(entries, fileEntry{
			Name: it.Name(),
			Dir:  dir,
			Icon: fileIconFor(it.Name(), dir),
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if a.Dir != b.Dir {
			return a.Dir
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	return fileListing{Dir: dir, Entries: entries, Capped: capped, Spoofed: spoofed}
}
