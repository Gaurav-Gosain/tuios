package worktree

import (
	"cmp"
	"context"
	"fmt"
	"hash/fnv"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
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
	out, err := runCtx(ctx, dir, nil, "for-each-ref", "--format=%(refname)%00%(objectname)%00%(parent)%00%(symref)%00%(contents)%1e", archiveRef(pane))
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
			closed, err := strconv.ParseInt(at, 10, 64)
			key, _, ok := checkpointKey(ref)
			if err != nil || closed <= 0 || !ok || archiveRef(key) != name {
				return nil, errfmt.Errorf("cannot read %s. Check the checkpoint index", name)
			}
			idx.entries = append(idx.entries, archivedCheckpoint{ref, parents[i], closed})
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
			fmt.Fprintf(&msg, "%s %d\n", e.ref, e.closed)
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

func includeArchived(ctx context.Context, dir, pane string, list []Checkpoint) ([]Checkpoint, error) {
	a, err := readArchive(ctx, dir, pane)
	if err != nil {
		return nil, err
	}
	if len(a) == 0 {
		return list, nil
	}
	seen := map[string]string{}
	for _, cp := range list {
		seen[cp.Ref] = cp.Commit
	}
	refs := map[string]string{}
	for _, idx := range a {
		for _, e := range idx.entries {
			key, _, _ := checkpointKey(e.ref)
			if pane != "" && key != pane {
				continue
			}
			if oid := seen[e.ref]; oid != "" {
				if oid != e.commit {
					return nil, errfmt.Errorf("two checkpoints use %s. Inspect commits %s and %s before continuing", e.ref, oid, e.commit)
				}
				continue
			}
			refs[e.commit] = e.ref
		}
	}
	archived, err := readCheckpointCommits(ctx, dir, refs)
	if err != nil {
		return nil, err
	}
	for i := range archived {
		archived[i].Ref = archiveRef(archived[i].Pane)
	}
	return append(list, archived...), nil
}

func readCheckpointCommits(ctx context.Context, dir string, refs map[string]string) ([]Checkpoint, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	var input strings.Builder
	for oid := range refs {
		input.WriteString(oid + "\n")
	}
	var list []Checkpoint
	out, err := runStdin(ctx, dir, nil, input.String(), "log", "--no-walk=unsorted", "--no-show-signature", "--no-decorate", "--no-notes", "--format=%H%x00%T%x00%P%x00%B%x1e", "--stdin")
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
		if title != "tuios checkpoint "+strconv.Itoa(cp.N) || !strings.Contains(f[3], "\nPane: "+cp.Pane+"\n") {
			return nil, errfmt.Errorf("cannot recognize %s as a checkpoint. Check the ref before you retry", cp.Ref)
		}
		list = append(list, cp)
		delete(refs, cp.Commit)
	}
	if len(refs) > 0 {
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
	slices.SortFunc(eligible, func(x, y archivedCheckpoint) int {
		if x.closed != y.closed {
			return cmp.Compare(x.closed, y.closed)
		}
		xp, xn, _ := checkpointKey(x.ref)
		yp, yn, _ := checkpointKey(y.ref)
		if xp == yp {
			return cmp.Compare(xn, yn)
		}
		return strings.Compare(xp, yp)
	})
	drop := map[string]bool{}
	for i, e := range eligible {
		age := (now.Unix() - e.closed) / 86400
		if age >= int64(policy.Days) || (age >= 7 && len(eligible)-i > policy.Limit) {
			drop[e.ref] = true
		}
		if len(drop) >= archiveBatch {
			break
		}
	}
	for _, idx := range a {
		n := len(idx.entries)
		idx.entries = slices.DeleteFunc(idx.entries, func(e archivedCheckpoint) bool { return drop[e.ref] })
		idx.dirty = n != len(idx.entries)
	}
	return len(drop)
}

// ArchiveCheckpoints moves one closed pane, or one batch of unowned
// numbered refs if migrate is set. Each archive commit has one parent per
// checkpoint and indexes them in order in its message. It never parents the
// previous index, so Git can collect expired snapshots. A pane lookup reads
// just one of the 16 indexes. No repository lock spans the two writes.
// Publishing first protects every commit even if the process dies between
// writes. The second transaction verifies the indexes and the original refs.
func ArchiveCheckpoints(ctx context.Context, dir, pane string, migrate bool, live map[string]bool, policy CheckpointRetention, now time.Time) (int, int, error) {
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
	var move []archivedCheckpoint
	if pane != "" || migrate {
		move, err = archiveCandidates(ctx, dir, pane, live, now)
		if err != nil {
			return 0, 0, err
		}
	}
	for _, e := range move {
		key, _, _ := checkpointKey(e.ref)
		name := archiveRef(key)
		idx := a[name]
		if idx == nil {
			idx = &checkpointIndex{}
			a[name] = idx
		}
		found := false
		for _, old := range idx.entries {
			if old.ref == e.ref && old.commit == e.commit {
				found = true
				break
			}
			if old.ref == e.ref || old.commit == e.commit {
				return 0, 0, errfmt.Errorf("checkpoint %s conflicts with %s. Inspect both commits before continuing", e.ref, old.ref)
			}
		}
		if !found {
			idx.entries = append(idx.entries, e)
			idx.dirty = true
		}
	}
	var publish strings.Builder
	for _, e := range move {
		fmt.Fprintf(&publish, "verify %s %s\n", e.ref, e.commit)
	}
	if err := a.publish(ctx, dir, &publish); err != nil {
		return 0, 0, err
	}
	if len(move) == 0 {
		return 0, expired, nil
	}
	var tx strings.Builder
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

func archiveCandidates(ctx context.Context, dir, pane string, live map[string]bool, now time.Time) ([]archivedCheckpoint, error) {
	prefix := CheckpointRefPrefix
	if pane != "" {
		prefix += pane + "/"
	}
	out, err := runCtx(ctx, dir, nil, "for-each-ref", "--format=%(refname) %(objectname) %(symref)", prefix)
	if err != nil {
		return nil, err
	}
	var move []archivedCheckpoint
	for line := range strings.SplitSeq(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		key, _, ok := checkpointKey(fields[0])
		if !ok || live[key] {
			continue
		}
		move = append(move, archivedCheckpoint{fields[0], fields[1], now.Unix()})
		if pane == "" && len(move) == archiveBatch {
			break
		}
	}
	refs := make(map[string]string, len(move))
	for _, e := range move {
		refs[e.commit] = e.ref
	}
	if len(refs) != len(move) {
		return nil, errfmt.Errorf("two refs point to the same checkpoint. Check the refs under %s", prefix)
	}
	if _, err := readCheckpointCommits(ctx, dir, refs); err != nil {
		return nil, err
	}
	return move, nil
}

func deleteArchived(ctx context.Context, dir string, cps []Checkpoint, tx *strings.Builder) error {
	a, err := readArchive(ctx, dir, "")
	if err != nil {
		return err
	}
	drop := map[string]string{}
	for _, cp := range cps {
		drop[CheckpointRefPrefix+cp.Pane+"/"+strconv.Itoa(cp.N)] = cp.Commit
	}
	for _, idx := range a {
		n := len(idx.entries)
		idx.entries = slices.DeleteFunc(idx.entries, func(e archivedCheckpoint) bool { return drop[e.ref] == e.commit })
		idx.dirty = n != len(idx.entries)
	}
	return a.publish(ctx, dir, tx)
}
