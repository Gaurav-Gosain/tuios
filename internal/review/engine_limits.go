package review

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

type readLimits struct {
	side  int64
	total int64
	lines int
	time  time.Duration
}

const (
	sideMaxMB  = 50
	totalMaxMB = 512
	sideLines  = 2_000_000
	fileTime   = 5 * time.Second
)

var defaultReadLimits = readLimits{side: sideMaxMB << 20, total: totalMaxMB << 20, lines: sideLines, time: fileTime}

var bigFileThreshold = "core.bigFileThreshold=" + strconv.Itoa(sideMaxMB) + "m"

const (
	skipUntracked = "untracked and larger than max_untracked_mb"
	skipSlow      = "it takes too long to compare"
	skipTogether  = "the changed files are too large to read together"
)

var (
	skipSize  = "larger than " + strconv.Itoa(sideMaxMB) + " MB"
	skipLines = "more than " + strconv.Itoa(sideLines) + " lines"
)

var errTooLarge = errors.New("review: the file is larger than the read limit")

func (l readLimits) overSize(size int64) string {
	if size > l.side {
		return skipSize
	}
	return skipTogether
}

func (l readLimits) tooManyLines(b []byte) bool {
	return len(b) > l.lines && bytes.Count(b, []byte{'\n'}) > l.lines
}

func readCapped(f *os.File, size, limit int64) ([]byte, error) {
	if size > limit {
		return nil, errTooLarge
	}
	var buf bytes.Buffer
	buf.Grow(int(size) + bytes.MinRead)
	if _, err := buf.ReadFrom(io.LimitReader(f, limit+1)); err != nil {
		return nil, err
	}
	if int64(buf.Len()) > limit {
		return nil, errTooLarge
	}
	return buf.Bytes(), nil
}

type blobInfo struct {
	id, kind string
	size     int64
}

type blobSet struct {
	blobs map[string][]byte
	ids   map[string]string
	over  map[string]int64
	left  int64
}

func catBatch(ctx context.Context, dir string, names []string, lim readLimits) (blobSet, error) {
	set := blobSet{blobs: map[string][]byte{}, ids: map[string]string{}, over: map[string]int64{}, left: lim.total}
	next, err := catBlobs(ctx, dir, names, &set, lim.side, &set.left)
	if err != nil || next >= len(names) {
		return set, err
	}
	names = names[next:]
	infos, err := catSizes(ctx, dir, names)
	if err != nil {
		return set, err
	}
	fits := make([]string, 0, len(names))
	room := set.left
	for _, n := range names {
		in, ok := infos[n]
		switch {
		case !ok || in.kind != "blob":
		case in.size > lim.side || in.size > room:
			set.ids[n] = in.id
			set.over[n] = in.size
		default:
			room -= in.size
			fits = append(fits, n)
		}
	}
	_, err = catBlobs(ctx, dir, fits, &set, lim.side, &set.left)
	return set, err
}

func catBlobs(ctx context.Context, dir string, names []string, set *blobSet, side int64, left *int64) (int, error) {
	next := len(names)
	err := catEach(ctx, dir, "--batch", names, func(i int, in blobInfo, r *bufio.Reader) (bool, error) {
		if in.kind == "blob" && (in.size > side || in.size > *left) {
			next = i
			return false, nil
		}
		if in.kind != "blob" {
			_, err := io.CopyN(io.Discard, r, in.size+1)
			return true, err
		}
		*left -= in.size
		body := make([]byte, in.size+1)
		if _, err := io.ReadFull(r, body); err != nil {
			return false, err
		}
		set.blobs[names[i]] = body[:in.size]
		set.ids[names[i]] = in.id
		return true, nil
	})
	return next, err
}

func catSizes(ctx context.Context, dir string, names []string) (map[string]blobInfo, error) {
	out := make(map[string]blobInfo, len(names))
	err := catEach(ctx, dir, "--batch-check", names, func(i int, in blobInfo, _ *bufio.Reader) (bool, error) {
		out[names[i]] = in
		return true, nil
	})
	return out, err
}

func catEach(ctx context.Context, dir, mode string, names []string, each func(i int, in blobInfo, r *bufio.Reader) (bool, error)) error {
	if len(names) == 0 {
		return nil
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := repoGit(ctx, dir, "cat-file", mode)
	cmd.Env = gitEnv(cmd.Env, nil)
	cmd.Stdin = strings.NewReader(strings.Join(names, "\n") + "\n")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	br := bufio.NewReaderSize(stdout, 64<<10)
	more := true
	var rerr error
	for i := range names {
		header, err := br.ReadString('\n')
		if err != nil {
			rerr = err
			break
		}
		header = strings.TrimSuffix(header, "\n")
		if header == names[i]+" missing" || header == names[i]+" ambiguous" {
			continue
		}
		f := strings.Fields(header)
		if len(f) != 3 {
			rerr = errfmt.Errorf("unexpected header %q", header)
			break
		}
		size, err := strconv.ParseInt(f[2], 10, 64)
		if err != nil || size < 0 {
			rerr = errfmt.Errorf("unexpected header %q", header)
			break
		}
		if more, rerr = each(i, blobInfo{id: f[0], kind: f[1], size: size}, br); !more || rerr != nil {
			break
		}
	}
	if rerr != nil || !more {
		cancel()
	}
	werr := cmd.Wait()
	if rerr != nil {
		return errfmt.Errorf("git cat-file: %w", rerr)
	}
	if more && werr != nil {
		return errfmt.Errorf("git cat-file: %s", strings.TrimSpace(stderr.String()+" "+werr.Error()))
	}
	return nil
}

func lineBreaks(name string) bool { return strings.ContainsAny(name, "\r\n") }

const treePathsMax = 200

func treeIDs(ctx context.Context, top, tree string, paths []string) (map[string]string, error) {
	ids := make(map[string]string, len(paths))
	for some := range slices.Chunk(paths, treePathsMax) {
		out, err := git(ctx, top, nil, append([]string{"--literal-pathspecs", "ls-tree", "-z", "--full-tree", "--", tree}, some...)...)
		if err != nil {
			return nil, err
		}
		for entry := range strings.SplitSeq(out, "\x00") {
			head, name, ok := strings.Cut(entry, "\t")
			if f := strings.Fields(head); ok && len(f) == 3 {
				ids[name] = f[2]
			}
		}
	}
	return ids, nil
}

func markLarge(ctx context.Context, dir string, files []File, limit int64) error {
	var ids []string
	for _, f := range files {
		if f.Binary {
			for _, id := range []string{f.oldOID, f.newOID} {
				if !isZeroOID(id) {
					ids = append(ids, id)
				}
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	infos, err := catSizes(ctx, dir, ids)
	if err != nil {
		return err
	}
	for i := range files {
		f := &files[i]
		if f.Binary && (infos[f.oldOID].size > limit || infos[f.newOID].size > limit) {
			f.Binary, f.Skipped, f.SkipReason, f.Hunks = false, true, skipSize, []Hunk{}
		}
	}
	return nil
}
