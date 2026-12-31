package worktree

import (
	"cmp"
	"context"
	"fmt"
	"hash/fnv"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

const (
	archivePrefix = "refs/tuios/archive/"
	archiveHeader = "tuios checkpoint archive v1"
	archiveBatch  = 128
)

func archiveRef(pane string) string {
	if pane == "" {
		return archivePrefix
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(pane))
	return archivePrefix + strconv.FormatUint(uint64(h.Sum32()%16), 16)
}

type archivedCheckpoint struct {
	ref, commit string
	closed      int64
	number      int
}

func (e archivedCheckpoint) index() string {
	pane, _, _ := checkpointKey(e.ref)
	return archiveRef(pane)
}

type checkpointIndex struct {
	tip     string
	entries []archivedCheckpoint
	dirty   bool
}

type checkpointArchive map[string]*checkpointIndex

func checkpointKey(ref string) (string, int, bool) {
	suffix, ok := strings.CutPrefix(ref, CheckpointRefPrefix)
	pane, num, slash := strings.Cut(suffix, "/")
	n, err := strconv.Atoi(num)
	return pane, n, ok && slash && err == nil && n > 0 && strconv.Itoa(n) == num && ValidPaneKey(pane) == nil
}

func readArchive(ctx context.Context, dir, pane string) (checkpointArchive, error) {
	out, err := runCtx(ctx, dir, []string{"GIT_NO_REPLACE_OBJECTS=1"}, "for-each-ref", "--format=%(refname)%00%(objectname)%00%(parent)%00%(symref)%00%(contents)%1e", archiveRef(pane))
	if err != nil {
		return nil, err
	}
	a := checkpointArchive{}
	for rec := range strings.SplitSeq(out, "\x1e") {
		rec = strings.TrimPrefix(rec, "\n")
		if rec == "" {
			continue
		}
		fields := strings.SplitN(rec, "\x00", 5)
		if len(fields) != 5 || fields[3] != "" {
			return nil, errfmt.Errorf("cannot read the checkpoint archive. Check the refs under %s", archivePrefix)
		}
		name := fields[0]
		parents := strings.Fields(fields[2])
		lines := strings.Split(strings.TrimSuffix(fields[4], "\n"), "\n")
		if lines[0] != archiveHeader || len(lines) != len(parents)+1 {
			return nil, errfmt.Errorf("cannot read %s. Check the archive version", name)
		}
		idx := &checkpointIndex{tip: fields[1]}
		for i, line := range lines[1:] {
			ref, at, _ := strings.Cut(line, " ")
			at, alias, remapped := strings.Cut(at, " ")
			closed, err := strconv.ParseInt(at, 10, 64)
			key, n, ok := checkpointKey(ref)
			if remapped {
				number, parseErr := strconv.Atoi(alias)
				ok = ok && parseErr == nil && number > n
				n = number
			}
			if err != nil || closed <= 0 || !ok || archiveRef(key) != name {
				return nil, errfmt.Errorf("cannot read %s. Check the checkpoint index", name)
			}
			idx.entries = append(idx.entries, archivedCheckpoint{ref, parents[i], closed, n})
		}
		a[name] = idx
	}
	return a, nil
}

func (a checkpointArchive) publish(ctx context.Context, dir string, tx *strings.Builder) error {
	var tree string
	for name, idx := range a {
		if !idx.dirty {
			continue
		}
		if len(idx.entries) == 0 {
			fmt.Fprintf(tx, "delete %s %s\n", name, idx.tip)
			continue
		}
		if tree == "" {
			out, err := runStdin(ctx, dir, nil, "", "mktree")
			if err != nil {
				return err
			}
			tree = strings.TrimSpace(out)
		}
		args := []string{"commit-tree", "--no-gpg-sign", tree}
		var msg strings.Builder
		msg.WriteString(archiveHeader + "\n")
		for _, e := range idx.entries {
			args = append(args, "-p", e.commit)
			fmt.Fprintf(&msg, "%s %d", e.ref, e.closed)
			if _, n, _ := checkpointKey(e.ref); e.number != n {
				fmt.Fprintf(&msg, " %d", e.number)
			}
			msg.WriteByte('\n')
		}
		out, err := runStdin(ctx, dir, checkpointEnv, msg.String(), args...)
		if err != nil {
			return err
		}
		tip := strings.TrimSpace(out)
		if idx.tip == "" {
			fmt.Fprintf(tx, "create %s %s\n", name, tip)
		} else {
			fmt.Fprintf(tx, "update %s %s %s\n", name, tip, idx.tip)
		}
		idx.tip = tip
	}
	if tx.Len() == 0 {
		return nil
	}
	_, err := runStdin(ctx, dir, nil, tx.String(), "update-ref", "--no-deref", "--stdin")
	return err
}

func compareCheckpoints(a, b Checkpoint) int {
	if a.Pane != b.Pane {
		return strings.Compare(a.Pane, b.Pane)
	}
	return cmp.Compare(a.N, b.N)
}

func includeArchived(ctx context.Context, dir, pane string, list []Checkpoint, read func(map[string]string) ([]Checkpoint, error)) ([]Checkpoint, error) {
	a, err := readArchive(ctx, dir, pane)
	if err != nil {
		return nil, err
	}
	if len(a) == 0 {
		return list, nil
	}
	refs := map[string]string{}
	numbers := map[string]int{}
	last := map[string]int{}
	for _, idx := range a {
		for _, e := range idx.entries {
			key, _, _ := checkpointKey(e.ref)
			if pane != "" && key != pane {
				continue
			}
			refs[e.commit] = e.ref
			numbers[e.commit] = e.number
			last[key] = max(last[key], e.number)
		}
	}
	sortx.SortFunc(list, compareCheckpoints)
	for i := range list {
		cp := &list[i]
		if refs[cp.Commit] == cp.Ref {
			cp.N = numbers[cp.Commit]
			delete(refs, cp.Commit)
			continue
		}
		cp.N = max(cp.N, last[cp.Pane]+1)
		last[cp.Pane] = cp.N
	}
	archived, err := read(refs)
	if err != nil {
		return nil, err
	}
	for i := range archived {
		archived[i].Ref = archiveRef(archived[i].Pane)
		archived[i].N = numbers[archived[i].Commit]
	}
	return append(list, archived...), nil
}

func readCheckpointCommits(ctx context.Context, dir string, refs map[string]string, strict bool) ([]Checkpoint, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	var input strings.Builder
	for oid := range refs {
		input.WriteString(oid + "\n")
	}
	var list []Checkpoint
	out, err := runStdin(ctx, dir, nil, input.String(), "log", "--no-walk=unsorted", "--encoding=none", "--no-show-signature", "--no-decorate", "--no-notes", "--format=%H%x00%T%x00%P%x00%B%x1e", "--stdin")
	if err != nil {
		return nil, err
	}
	for rec := range strings.SplitSeq(out, "\x1e") {
		rec = strings.TrimPrefix(rec, "\n")
		if rec == "" {
			continue
		}
		f := strings.SplitN(rec, "\x00", 4)
		if len(f) != 4 {
			return nil, errfmt.Errorf("cannot read a checkpoint. Check the repository with git fsck")
		}
		cp, ok := parseCheckpoint(refs[f[0]], f[0], f[1], f[2], f[3])
		if !ok {
			return nil, errfmt.Errorf("cannot read checkpoint %s. Check the archive", f[0])
		}
		title, _, _ := strings.Cut(f[3], "\n")
		title, _, _ = strings.Cut(title, ": ")
		if strict && (title != "tuios checkpoint "+strconv.Itoa(cp.N) || !strings.Contains(f[3], "\nPane: "+cp.Pane+"\n")) {
			return nil, errfmt.Errorf("cannot recognize %s as a checkpoint. Check the ref before you retry", cp.Ref)
		}
		list = append(list, cp)
		delete(refs, cp.Commit)
	}
	if strict && len(refs) > 0 {
		return nil, errfmt.Errorf("some checkpoints are missing. Check the repository with git fsck")
	}
	return list, nil
}

// CheckpointRetention applies only to closed panes. The count is a soft
// target so a bulk upgrade or a busy day cannot immediately erase undo.
type CheckpointRetention struct {
	Days, Limit int
}

func (a checkpointArchive) prune(now time.Time, policy CheckpointRetention, live map[string]bool) int {
	var eligible []archivedCheckpoint
	var due bool
	for _, idx := range a {
		for _, e := range idx.entries {
			pane, _, _ := checkpointKey(e.ref)
			if !live[pane] {
				eligible = append(eligible, e)
				age := (now.Unix() - e.closed) / 86400
				due = due || age >= int64(min(7, policy.Days))
			}
		}
	}
	if !due {
		return 0
	}
	sortx.SortFunc(eligible, func(x, y archivedCheckpoint) int {
		if x.closed != y.closed {
			return cmp.Compare(x.closed, y.closed)
		}
		xp, _, _ := checkpointKey(x.ref)
		yp, _, _ := checkpointKey(y.ref)
		if xp == yp {
			return cmp.Compare(x.number, y.number)
		}
		return strings.Compare(xp, yp)
	})
	drop := map[string]bool{}
	for i, e := range eligible {
		age := (now.Unix() - e.closed) / 86400
		if age >= int64(policy.Days) || (age >= 7 && len(eligible)-i > policy.Limit) {
			drop[e.commit] = true
		}
		if len(drop) >= archiveBatch {
			break
		}
	}
	for _, idx := range a {
		n := len(idx.entries)
		idx.entries = sortx.DeleteFunc(idx.entries, func(e archivedCheckpoint) bool { return drop[e.commit] })
		idx.dirty = n != len(idx.entries)
	}
	return len(drop)
}

// Archive moves one closed pane, or at most 128 numbered refs from groups
// unowned here with no checkpoint in the last 14 days. Each
// archive commit indexes its checkpoint parents. It never parents the
// previous index, so Git can collect expired snapshots. A pane lookup reads
// just one of the 16 indexes. No repository lock spans the two writes.
// Publishing first protects every commit even if the process dies between
// writes. The second transaction verifies the indexes and the original refs.
// Both transactions check for a concurrent save at the next number.
// The index remembers when each checkpoint was taken, so a group with a
// recent one costs no read. The other groups are read in full before their
// timestamps are tested, even across a batch boundary. Keep the largest
// number until last for older writers.
func (x *CheckpointIndex) Archive(ctx context.Context, dir, pane string, live map[string]bool, policy CheckpointRetention, now time.Time) (int, int, error) {
	if pane != "" {
		if err := ValidPaneKey(pane); err != nil {
			return 0, 0, err
		}
	}
	if policy.Days <= 0 || policy.Limit <= 0 || now.Unix() <= 0 {
		return 0, 0, errfmt.Errorf("invalid checkpoint retention. Check the clock and the retention settings")
	}
	a, err := readArchive(ctx, dir, "")
	if err != nil {
		return 0, 0, err
	}
	expired := a.prune(now, policy, live)
	limit := 0
	if pane == "" {
		limit = archiveBatch
	}
	plan, err := x.archiveCandidates(ctx, dir, pane, live, now, limit)
	if err != nil {
		return 0, 0, err
	}
	return a.move(ctx, dir, plan.entries, plan.next, expired)
}

func (a checkpointArchive) move(ctx context.Context, dir string, move []archivedCheckpoint, next map[string]string, expired int) (int, int, error) {
	for _, e := range move {
		key, _, _ := checkpointKey(e.ref)
		name := archiveRef(key)
		idx := a[name]
		if idx == nil {
			idx = &checkpointIndex{}
			a[name] = idx
		}
		found := false
		prefix := CheckpointRefPrefix + key + "/"
		for _, old := range idx.entries {
			if old.ref == e.ref && old.commit == e.commit {
				found = true
				break
			}
			if strings.HasPrefix(old.ref, prefix) {
				e.number = max(e.number, old.number+1)
			}
			if old.commit == e.commit {
				return 0, 0, errfmt.Errorf("checkpoint %s conflicts with %s. Inspect both commits before continuing", e.ref, old.ref)
			}
		}
		if !found {
			idx.entries = append(idx.entries, e)
			idx.dirty = true
		}
	}
	var publish, tx strings.Builder
	checked := map[string]bool{}
	for _, e := range move {
		pane, _, _ := checkpointKey(e.ref)
		if !checked[pane] {
			fmt.Fprintf(&publish, "verify %s\n", next[pane])
			fmt.Fprintf(&tx, "verify %s\n", next[pane])
			checked[pane] = true
		}
	}
	for _, e := range move {
		fmt.Fprintf(&publish, "verify %s %s\n", e.ref, e.commit)
	}
	if err := a.publish(ctx, dir, &publish); err != nil {
		return 0, 0, err
	}
	if len(move) == 0 {
		return 0, expired, nil
	}
	verified := map[string]bool{}
	for _, e := range move {
		key, _, _ := checkpointKey(e.ref)
		name := archiveRef(key)
		if !verified[name] {
			fmt.Fprintf(&tx, "verify %s %s\n", name, a[name].tip)
			verified[name] = true
		}
		fmt.Fprintf(&tx, "delete %s %s\n", e.ref, e.commit)
	}
	if _, err := runStdin(ctx, dir, nil, tx.String(), "update-ref", "--no-deref", "--stdin"); err != nil {
		return 0, expired, err
	}
	return len(move), expired, nil
}

// CheckpointMigration holds the exact numbered refs and commits in a preview.
type CheckpointMigration struct {
	dir     string
	entries []archivedCheckpoint
	next    map[string]string
}

// PlanCheckpointMigration previews all unowned groups, including recent ones.
// It neither writes Git objects nor runs retention.
func PlanCheckpointMigration(ctx context.Context, dir string, live map[string]bool) (*CheckpointMigration, error) {
	return new(CheckpointIndex).archiveCandidates(ctx, dir, "", live, time.Now(), 0)
}

// Counts reports the number of checkpoints and panes in the preview.
func (p *CheckpointMigration) Counts() (int, int) {
	return len(p.entries), len(p.next)
}

// Apply moves only the refs in the preview, and writes each of the 16 indexes
// once. A concurrent save or change to an index stops that index and leaves
// the original commits reachable. The indexes before it keep their part.
func (p *CheckpointMigration) Apply(ctx context.Context) (int, error) {
	sortx.SortStableFunc(p.entries, func(a, b archivedCheckpoint) int {
		return strings.Compare(a.index(), b.index())
	})
	moved := 0
	for rest := p.entries; len(rest) > 0; {
		end := 1
		for end < len(rest) && rest[end].index() == rest[0].index() {
			end++
		}
		batch := rest[:end]
		rest = rest[end:]
		a, err := readArchive(ctx, p.dir, "")
		if err != nil {
			return moved, err
		}
		n, _, err := a.move(ctx, p.dir, batch, p.next, 0)
		if err != nil {
			return moved, err
		}
		moved += n
	}
	return moved, nil
}

func (x *CheckpointIndex) archiveCandidates(ctx context.Context, dir, pane string, live map[string]bool, now time.Time, limit int) (*CheckpointMigration, error) {
	prefix := CheckpointRefPrefix
	if pane != "" {
		prefix += pane + "/"
	}
	names, err := checkpointNames(ctx, dir, prefix)
	if err != nil {
		return nil, err
	}
	names = sortx.DeleteFunc(names, func(cp Checkpoint) bool { return live[cp.Pane] })
	plan := &CheckpointMigration{dir: dir, next: map[string]string{}}
	cutoff := now.Add(-14 * 24 * time.Hour).UnixNano()
	if limit > 0 {
		if err := x.learn(ctx, dir, names); err != nil {
			return nil, err
		}
		recent := map[string]bool{}
		for _, cp := range names {
			recent[cp.Pane] = recent[cp.Pane] || cp.At >= cutoff
		}
		names = sortx.DeleteFunc(names, func(cp Checkpoint) bool { return recent[cp.Pane] })
	}
	var pending []archivedCheckpoint
	flush := func() error {
		refs := make(map[string]string, len(pending))
		for _, e := range pending {
			refs[e.commit] = e.ref
		}
		if len(refs) != len(pending) {
			return errfmt.Errorf("two refs point to the same checkpoint. Check the refs under %s", prefix)
		}
		list, err := readCheckpointCommits(ctx, dir, refs, true)
		if err != nil {
			return err
		}
		sortx.SortFunc(list, compareCheckpoints)
		for len(list) > 0 {
			key := list[0].Pane
			end := 0
			recent := false
			for end < len(list) && list[end].Pane == key {
				recent = recent || list[end].At <= 0 || list[end].At >= cutoff
				end++
			}
			group := list[:end]
			list = list[end:]
			if limit > 0 && recent {
				continue
			}
			plan.next[key] = CheckpointRefPrefix + key + "/" + strconv.Itoa(group[len(group)-1].N+1)
			for _, cp := range group {
				plan.entries = append(plan.entries, archivedCheckpoint{cp.Ref, cp.Commit, now.Unix(), cp.N})
				if limit > 0 && len(plan.entries) == limit {
					return nil
				}
			}
		}
		pending = pending[:0]
		return nil
	}
	var last string
	for _, cp := range names {
		if cp.Pane != last && len(pending) >= archiveBatch {
			if err := flush(); err != nil {
				return nil, err
			}
			if limit > 0 && len(plan.entries) == limit {
				return plan, nil
			}
		}
		last = cp.Pane
		pending = append(pending, archivedCheckpoint{ref: cp.Ref, commit: cp.Commit})
	}
	return plan, flush()
}

func deleteArchived(ctx context.Context, dir string, cps []Checkpoint, tx *strings.Builder) error {
	a, err := readArchive(ctx, dir, "")
	if err != nil {
		return err
	}
	drop := map[string]bool{}
	for _, cp := range cps {
		drop[cp.Commit] = true
	}
	for _, idx := range a {
		n := len(idx.entries)
		idx.entries = sortx.DeleteFunc(idx.entries, func(e archivedCheckpoint) bool { return drop[e.commit] })
		idx.dirty = n != len(idx.entries)
	}
	return a.publish(ctx, dir, tx)
}
