package review

import (
	"bytes"
	"context"
	"hash/maphash"
	"sort"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

const (
	renamePairsMax = 64
	renameSizeMax  = 1 << 20
	renameScoreMin = 0.5
)

type renameText struct {
	text   []byte
	split  bool
	hashes []uint64
}

func isCachedRenameDeletion(c change, s side) bool {
	return !s.drop && s.cached != nil && !s.newOK && !isZeroOID(c.oldOID) && c.oldPath == "" && !s.cached.file.Binary
}

func pairRenames(ctx context.Context, changes []change, sides []side) error {
	var gone, fresh []int
	cachedGone := 0
	for i, c := range changes {
		s := &sides[i]
		switch {
		case isCachedRenameDeletion(c, *s):
			cachedGone++
		case s.drop || s.cached != nil || s.binary || s.skip != "":
		case !s.newOK && s.oldOK && c.oldPath == "":
			gone = append(gone, i)
		case c.untracked && s.newOK:
			fresh = append(fresh, i)
		}
	}
	if len(gone) == 0 || len(fresh) == 0 || len(gone)+cachedGone > renamePairsMax || len(fresh) > renamePairsMax {
		return nil
	}
	seed := maphash.MakeSeed()
	news := make([]renameText, len(fresh))
	for k, f := range fresh {
		news[k].text = sides[f].new
	}
	used := make([]bool, len(fresh))
	for _, g := range gone {
		old := renameText{text: sides[g].old}
		best, bestScore := -1, renameScoreMin
		for k := range fresh {
			if used[k] {
				continue
			}
			if err := ctx.Err(); err != nil {
				return errfmt.Errorf("review diff: %w", err)
			}
			if score := similarity(seed, &old, &news[k], bestScore); score >= bestScore {
				best, bestScore = k, score
			}
		}
		if best < 0 {
			continue
		}
		used[best] = true
		f := fresh[best]
		c := &changes[f]
		c.oldPath, c.oldOID, c.oldMode, c.untracked = changes[g].path, changes[g].oldOID, changes[g].oldMode, false
		sides[f].old, sides[f].oldOK = sides[g].old, true
		sides[g].drop = true
	}
	return nil
}

func similarity(seed maphash.Seed, a, b *renameText, least float64) float64 {
	if len(a.text) == 0 || len(b.text) == 0 {
		return 0
	}
	if bytes.Equal(a.text, b.text) {
		return 1
	}
	if len(a.text) > renameSizeMax || len(b.text) > renameSizeMax {
		return 0
	}
	x, y := a.lines(seed), b.lines(seed)
	if min(len(x), len(y))*2 < max(len(x), len(y)) {
		return 0
	}
	total := float64(len(x) + len(y))
	common, i, j := 0, 0, 0
	for i < len(x) && j < len(y) {
		switch {
		case x[i] == y[j]:
			common++
			i++
			j++
			continue
		case x[i] < y[j]:
			i++
		default:
			j++
		}
		if float64(2*(common+min(len(x)-i, len(y)-j)))/total < least {
			return 0
		}
	}
	return float64(2*common) / total
}

func (r *renameText) lines(seed maphash.Seed) []uint64 {
	if r.split {
		return r.hashes
	}
	r.split = true
	text := bytes.TrimSuffix(r.text, []byte{'\n'})
	r.hashes = make([]uint64, 0, bytes.Count(text, []byte{'\n'})+1)
	for line := range bytes.SplitSeq(text, []byte{'\n'}) {
		r.hashes = append(r.hashes, maphash.Bytes(seed, line))
	}
	sort.Slice(r.hashes, func(i, j int) bool { return r.hashes[i] < r.hashes[j] })
	return r.hashes
}
