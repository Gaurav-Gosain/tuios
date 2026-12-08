package app

import (
	"cmp"
	"math/rand/v2"
	"runtime"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

// TestBoardSortsALongColumnByItsKeys holds the sort of a task board column to
// a budget, and the order it must keep. A session holds up to 1000 cards, the
// board lists every session's, and Done only grows, so a column can hold
// thousands of rows, and the rows are built again on every task event, every
// change of the agents or the Inbox and every minute.
//
// The budget compares two Done columns timed in the same run: 2000 cards (two
// sessions of 1000) and 500 cards (two of 250), stage times shuffled with a
// fixed seed. Each column is sorted 9 times, the two in turn, after a GC, and
// each keeps its fastest sort, because load only adds time. It is skipped
// under -race and -short. A sort by keys costs n log n: on an i7-10700 the
// larger column took 2.6 to 4 times as long in 20 runs, and the ceiling is 10
// times. A sort by insertion costs n squared: it took 0.84 to 0.92 ms at 500
// cards and 11.6 to 12.7 ms at 2000, 14 times as long. A fixed ceiling of 10
// ms failed on a shared runner at 12.4 ms.
//
// The order is worked out here by its own rule: a blocked card first, then a
// card whose holder needs the person, then the rest; within each, the oldest
// stage time first; on equal stage times, the order the cards were given.
//
// The allocations do not grow with the rows: a row is built once, in its
// place, and its key once per change of the cards, so a column of 1000 rows
// allocates as often as one of 25.
//
// How this test could pass wrongly, and what stops it:
//   - A fixture already in order: the cards are given out of id order, their
//     stage times shuffled, with four cards to a stage time, all three ranks,
//     and a card of the last rank older than a blocked card and than one
//     whose holder needs the person. The fixture is checked for each.
//   - Rows compared by position: a row is named by its card's session and id.
//   - A budget so loose the base meets it: insertion takes 14 times as long
//     at 4 times the cards, over the ceiling of 10.
//   - A column under the cutoff: the timed column holds 2000 rows, and every
//     subtest checks the column holds the rows it was given.
func TestBoardSortsALongColumnByItsKeys(t *testing.T) {
	t.Run("budget", func(t *testing.T) {
		if testing.Short() {
			t.Skip("timing budget")
		}
		if raceEnabled {
			t.Skip("timings are not meaningful under -race")
		}
		type column struct {
			m     *OS
			list  []sidebarAgentEntry
			done  int
			cards int
			best  time.Duration
		}
		open := func(per int) *column {
			cards := append(boardSortCards("s", per, 91), boardSortCards("s2", per, 92)...)
			m, done := boardSortOS(t, cards)
			return &column{m: m, list: m.cockpitList(), done: done, cards: len(cards), best: time.Duration(1<<63 - 1)}
		}
		small, large := open(250), open(1000)
		for range 9 {
			for _, c := range []*column{small, large} {
				runtime.GC()
				start := time.Now()
				rows := c.m.boardStageItems(c.list)[c.done]
				c.best = min(c.best, time.Since(start))
				if len(rows) != c.cards {
					t.Fatalf("the Done column holds %d rows, want the %d cards given", len(rows), c.cards)
				}
			}
		}
		const ceiling = 10
		t.Logf("fastest of 9 sorts of a Done column: %v at %d cards, %v at %d", large.best, large.cards, small.best, small.cards)
		if large.best > ceiling*small.best {
			t.Errorf("sorting a Done column took %v at %d cards and %v at %d, want at most %d times as long for 4 times the cards", large.best, large.cards, small.best, small.cards, ceiling)
		}
	})

	t.Run("order", func(t *testing.T) {
		for _, n := range []int{24, 25, 1000} {
			t.Run(strconv.Itoa(n)+" rows", func(t *testing.T) {
				cards := boardSortCards("s", n, 7)
				boardSortFixtureHolds(t, cards)
				m, done := boardSortOS(t, cards)
				rows := m.boardStageItems(m.cockpitList())[done]
				got := make([]string, 0, len(rows))
				for _, r := range rows {
					c := m.Inbox.ck.cards[r.card]
					got = append(got, c.Session+"/"+c.ID)
				}
				if want := boardSortWant(cards); !slices.Equal(got, want) {
					t.Errorf("a Done column of %d cards is in the order\n%v\nwant\n%v", n, got, want)
				}
			})
		}
	})

	t.Run("allocations do not grow with the rows", func(t *testing.T) {
		skipAllocCountsUnderRace(t)
		allocs := func(cards []session.TaskRow) float64 {
			m, done := boardSortOS(t, cards)
			list := m.cockpitList()
			if rows := m.boardStageItems(list)[done]; len(rows) != len(cards) {
				t.Fatalf("the Done column holds %d rows, want the %d cards given", len(rows), len(cards))
			}
			return testing.AllocsPerRun(20, func() { _ = m.boardStageItems(list) })
		}
		at25, at1000 := allocs(boardSortCards("s", 25, 7)), allocs(boardSortCards("s", 1000, 7))
		t.Logf("boardStageItems allocates %v times at 25 rows and %v at 1000", at25, at1000)
		if at1000 > at25 {
			t.Errorf("a Done column of 1000 rows allocates %v times and one of 25 rows %v: want no more at 1000", at1000, at25)
		}
	})
}

func boardSortOS(t *testing.T, cards []session.TaskRow) (*OS, int) {
	t.Helper()
	m := benchAgents200OS(t)
	m.applyInboxSnapshot(InboxSnapshotMsg{Items: benchInboxItems(), Cards: cards})
	done := slices.Index(session.TaskStages, session.TaskStageDone)
	if done < 0 {
		t.Fatal("no Done stage")
	}
	return m, done
}

func boardSortCards(sess string, n int, seed uint64) []session.TaskRow {
	r := rand.New(rand.NewPCG(seed, uint64(n)))
	ids, ages := r.Perm(n), r.Perm(n)
	anchor := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC).UnixNano()
	cards := make([]session.TaskRow, 0, n)
	for i := range n {
		c := session.TaskRow{
			ID: "t" + strconv.Itoa(ids[i]+1), Session: sess, Title: "make the retry jitter configurable " + strconv.Itoa(i),
			Stage: session.TaskStageDone, StageAt: anchor - int64(ages[i]/4)*int64(time.Second),
		}
		holder := func(state string) *session.TaskHolder {
			return &session.TaskHolder{Window: "gone" + strconv.Itoa(i), Name: "task" + strconv.Itoa(i), Harness: "codex", State: state, HeldAt: anchor}
		}
		switch i % 5 {
		case 0:
			c.Blocked = &session.TaskBlock{Reason: "waits on the api review", At: anchor}
			if i%10 == 0 {
				c.Holder = holder("needs_input")
			}
		case 1:
			c.Holder = holder("needs_input")
		case 2:
			c.Holder = holder("working")
		}
		cards = append(cards, c)
	}
	return cards
}

func boardSortRank(c session.TaskRow) int {
	switch {
	case c.Blocked != nil:
		return 0
	case c.Holder != nil && c.Holder.State == "needs_input":
		return 1
	}
	return 2
}

func boardSortWant(cards []session.TaskRow) []string {
	want := make([]string, 0, len(cards))
	for rank := range 3 {
		var at []int
		for i, c := range cards {
			if boardSortRank(c) == rank {
				at = append(at, i)
			}
		}
		slices.SortFunc(at, func(a, b int) int {
			return cmp.Or(cmp.Compare(cards[a].StageAt, cards[b].StageAt), cmp.Compare(a, b))
		})
		for _, i := range at {
			want = append(want, cards[i].Session+"/"+cards[i].ID)
		}
	}
	return want
}

func boardSortFixtureHolds(t *testing.T, cards []session.TaskRow) {
	t.Helper()
	ranks := map[int]bool{}
	ties, idsInOrder, timesInOrder := false, true, true
	seen := map[[2]int64]bool{}
	oldest := [3]int64{1<<63 - 1, 1<<63 - 1, 1<<63 - 1}
	newest := [3]int64{-1 << 63, -1 << 63, -1 << 63}
	for i, c := range cards {
		rank := boardSortRank(c)
		ranks[rank] = true
		k := [2]int64{int64(rank), c.StageAt}
		ties = ties || seen[k]
		seen[k] = true
		oldest[rank], newest[rank] = min(oldest[rank], c.StageAt), max(newest[rank], c.StageAt)
		if i > 0 {
			prev, _ := strconv.Atoi(cards[i-1].ID[1:])
			cur, _ := strconv.Atoi(c.ID[1:])
			idsInOrder = idsInOrder && prev < cur
			timesInOrder = timesInOrder && cards[i-1].StageAt <= c.StageAt
		}
	}
	switch {
	case len(ranks) != 3:
		t.Fatalf("the fixture holds ranks %v, want all three", ranks)
	case !ties:
		t.Fatal("the fixture holds no two cards of the same rank and stage time")
	case idsInOrder:
		t.Fatal("the fixture's cards are in the order of their ids")
	case timesInOrder:
		t.Fatal("the fixture's stage times are in the cards' order")
	case len(cards) >= 24 && (oldest[2] >= newest[0] || oldest[2] >= newest[1]):
		t.Fatal("no card of the last rank is older than a blocked card and than one that needs the person")
	}
}
