// Package review reads what an agent changed in a git worktree and carries
// the notes a person leaves on it back to the agent.
//
// It has four parts:
//
//   - Build reads the diff of a worktree's working state, committed or not,
//     against a base or against another worktree of the same repository. The
//     working state is written as a git tree through a temporary index
//     (worktree.SnapshotTree), so the worktree's own index and files are
//     never changed: what the agent staged stays staged and nothing is added.
//   - ParseRawNumstat and the unified diff reader turn git's output into
//     files, hunks and lines, with caps on files, bytes and lines per file.
//   - Anchor and AnchorHunk find a note's line again after the diff moved.
//   - Compose writes the notes as the one message an agent receives.
//
// The package runs git and reads files. It keeps no state: the notes
// themselves are held by the daemon (internal/session).
package review

// Line ops, as a diff line reports them.
const (
	// OpContext is a line both sides have.
	OpContext = "context"
	// OpAdd is a line only the new side has.
	OpAdd = "add"
	// OpDelete is a line only the old side has.
	OpDelete = "delete"
)

// File statuses, as a changed file reports them.
const (
	StatusAdded     = "A"
	StatusModified  = "M"
	StatusDeleted   = "D"
	StatusRenamed   = "R"
	StatusUntracked = "U"
)

// Sides of a diff a note sits on.
const (
	SideNew = "new"
	SideOld = "old"
)

// Limits bound one diff. Past a limit a file is listed with its counts only
// and marked truncated.
type Limits struct {
	// Files is how many files carry hunks. The rest carry counts only.
	Files int
	// Bytes is how much unified diff text is read in all.
	Bytes int
	// LinesPerFile is how many diff lines one file may carry.
	LinesPerFile int
}

// DefaultLimits are the caps review-diff applies: 400 files, 2 MiB of diff
// text and 5000 lines in one file.
var DefaultLimits = Limits{Files: 400, Bytes: 2 << 20, LinesPerFile: 5000}

// Line is one line of a hunk. Old and New are its line numbers on each side,
// zero on the side it is not on.
type Line struct {
	Op   string `json:"op"`
	Old  int    `json:"old,omitempty"`
	New  int    `json:"new,omitempty"`
	Text string `json:"text"`
	// NoNewline marks the last line of a side that has no newline at its
	// end ("\ No newline at end of file").
	NoNewline bool `json:"no_newline,omitempty"`
	// HL is the line's syntax colour, filled in only when review-diff is
	// asked to highlight: [start, end, class] runs in bytes of Text, class
	// a diffview.Class. Absent for a plain line.
	HL [][3]int `json:"hl,omitempty"`
	// Changed is the parts of a removed or added line that changed against
	// the line it pairs with, word by word: [start, end, start, end, ...] in
	// bytes of Text, in order, filled in like HL. Absent when there is no
	// such part.
	Changed []int `json:"changed,omitempty"`
	// Origin says who made the line: an index into the review's authors,
	// plus one, so 0 is "not asked". See Origins.
	Origin int `json:"origin,omitempty"`
	// Unsure marks an origin that may be wrong: an agent's turn the line is
	// credited to, that the agent's own edits do not show.
	Unsure bool `json:"unsure,omitempty"`
	// Moved marks a line of a block that moved: on a removed line, the line
	// of the new side it moved to, and on an added line, the line of the old
	// side it came from. Zero for a line that did not move. See MarkMoves.
	Moved int `json:"moved,omitempty"`
	// MovedPath is the other file of a line that moved between files, empty
	// for a move inside one file.
	MovedPath string `json:"moved_path,omitempty"`
	raw       string
}

// Hunk is one hunk of a file's diff.
type Hunk struct {
	Header   string `json:"header"`
	OldStart int    `json:"old_start"`
	OldLines int    `json:"old_lines"`
	NewStart int    `json:"new_start"`
	NewLines int    `json:"new_lines"`
	Lines    []Line `json:"lines"`
	// Rows is how many lines a hunk of a paged file holds. Its Lines are
	// then empty, and Engine.Page reads them a window at a time.
	Rows int `json:"rows,omitempty"`
	// Origin is who made most of the hunk's lines, an index into the
	// review's authors plus one, and Also the next most, 0 for none. Both
	// are 0 when the review was not asked for origins. See NameHunks.
	Origin int `json:"origin,omitempty"`
	Also   int `json:"also,omitempty"`
	// Unsure marks a main author that may be wrong.
	Unsure bool `json:"unsure,omitempty"`
	// Who names the authors in words, as the review view's chip does:
	// "claude-code · turn 2", "you · not in a turn", "claude-code · turn 2
	// + aider".
	Who string `json:"who,omitempty"`
}

// File is one changed file.
type File struct {
	Path string `json:"path"`
	// OldPath is the path before a rename, empty otherwise.
	OldPath string `json:"old_path,omitempty"`
	// Status is A, M, D, R or U (untracked: new and not yet added to git).
	Status  string `json:"status"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
	Binary  bool   `json:"binary,omitempty"`
	// Truncated marks a file past a limit: its counts are right and its
	// hunks are left out.
	Truncated bool `json:"truncated,omitempty"`
	// Paged marks a file past the line limit of a read with Options.Paged:
	// its hunks carry their headers and Rows, and no lines.
	Paged bool `json:"paged,omitempty"`
	// Skipped marks a file left out for its size: an untracked file larger than
	// Options.MaxUntracked, or any file with a side larger than 50 MB or
	// longer than 2,000,000 lines, or past 512 MB for all the files of one
	// diff. A file whose sides take too long to compare is skipped too. It
	// has no counts and no hunks.
	Skipped bool `json:"skipped,omitempty"`
	// SkipReason says in words why the file was skipped: "larger than 50 MB".
	SkipReason       string `json:"skip_reason,omitempty"`
	Hunks            []Hunk `json:"hunks"`
	oldMode, newMode string
	oldOID, newOID   string
}

// WhySkipped is SkipReason, or the reason a daemon that does not send one
// has: an untracked file larger than max_untracked_mb.
func (f *File) WhySkipped() string {
	if f.SkipReason == "" {
		return skipUntracked
	}
	return f.SkipReason
}

// Totals sum a diff.
type Totals struct {
	Files   int `json:"files"`
	Added   int `json:"added"`
	Removed int `json:"removed"`
}

// Diff is what Build reads.
type Diff struct {
	// Base is the base as it was named, empty for a diff against another
	// worktree.
	Base string `json:"base"`
	// BaseSHA is the commit the diff runs from: the merge base of HEAD and
	// the named base, or HEAD for uncommitted changes only.
	BaseSHA string `json:"base_sha"`
	// Uncommitted says the diff runs from HEAD: asked for, or no base could
	// be found.
	Uncommitted bool `json:"uncommitted,omitempty"`
	// TreeSHA is the tree the working state was written as.
	TreeSHA string `json:"tree_sha"`
	// AgainstTree is the other worktree's tree, for a diff against one.
	AgainstTree string `json:"against_tree,omitempty"`
	Files       []File `json:"files"`
	Totals      Totals `json:"totals"`
	Truncated   bool   `json:"truncated"`
}

// FileByPath finds a file of the diff by its path, nil for none.
func (d *Diff) FileByPath(path string) *File {
	if d == nil {
		return nil
	}
	for i := range d.Files {
		if d.Files[i].Path == path {
			return &d.Files[i]
		}
	}
	return nil
}

// Note is one review note on a pane's changes.
type Note struct {
	ID string `json:"id"`
	// Path is the file, relative to the worktree's root.
	Path string `json:"path"`
	// Side is new or old: which side's numbering Line is on.
	Side string `json:"side"`
	// Line is the line the note is on. For a note on a hunk it is the hunk's
	// first line on Side.
	Line int `json:"line"`
	// Quote is the text of the line, which finds it again when it moves.
	// Empty for a note on a hunk.
	Quote string `json:"quote,omitempty"`
	// HunkHeader is the header of the hunk a note on a whole hunk is on.
	HunkHeader string `json:"hunk_header,omitempty"`
	Text       string `json:"text"`
	// By is who wrote it: human, a pane's window id, shell, or link:HOST.
	By string `json:"by"`
	// WithKey says that a machine wrote it over a link that proved its paired
	// key, so what the machine may do only with that key counts for the note.
	WithKey bool `json:"with_key,omitempty"`
	// At is when it was written or last edited, Unix nanoseconds.
	At int64 `json:"at"`
	// SentAt is when send-review last handed it to the agent, zero for never.
	SentAt int64 `json:"sent_at,omitempty"`
	// To is who the note goes to: the window id of an agent pane, NoteToPerson
	// for a note that stays with the person, or empty for the pane the notes
	// are on.
	To string `json:"to,omitempty"`
	// Outdated says its line could not be found again.
	Outdated bool `json:"outdated,omitempty"`
}

// NoteToPerson is the To of a note that stays with the person: send-review
// never sends it.
const NoteToPerson = "person"

// IsHunk reports whether the note is on a whole hunk.
func (n *Note) IsHunk() bool { return n.HunkHeader != "" }
