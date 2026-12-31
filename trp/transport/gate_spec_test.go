//go:build spec

package transport

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"os/exec"
	"strings"
	"testing"
	"time"
)

var (
	gateSeed  = flag.Uint64("gate.seed", 0, "seed of the random pools; 0 picks one from the clock")
	gatePools = flag.Int("gate.n", 20000, "number of random pools")
	gateBin   = flag.String("gate.bin", "../../spec/gate/.lake/build/bin/gatespec", "the Lean model's executable")
)

const gateSteps = 40

type gateRun struct {
	r       *rand.Rand
	p       pool
	now     int
	next    int
	perHost int
	noisy   bool
	ids     map[*ticket]int
}

func (g *gateRun) at(ms int) time.Time {
	return time.Unix(0, 0).Add(time.Duration(ms) * time.Millisecond)
}

func (g *gateRun) waits() string {
	ids := make([]string, 0, len(g.p.waiting))
	for _, t := range g.p.waiting {
		ids = append(ids, fmt.Sprint(g.ids[t]))
	}
	return strings.Join(ids, " ")
}

func (g *gateRun) give() (step, did string) {
	g.next++
	network := g.r.IntN(4)
	host := network*3 + g.r.IntN(3)
	if g.noisy && g.r.IntN(2) == 0 {
		network, host = 0, 0
	}
	since := g.now
	if g.r.IntN(5) == 0 {
		since = max(0, g.now-g.r.IntN(6000))
	}
	t := &ticket{at: g.at(since)}
	before := append([]*ticket(nil), g.p.waiting...)
	g.ids[t] = g.next
	did = "refuse"
	if g.p.give(t, fmt.Sprint("n", network), fmt.Sprint("h", host), g.perHost, g.at(g.now)) {
		did = "room"
		for _, o := range before {
			if o.evicted {
				did = fmt.Sprint("evict ", g.ids[o])
			}
		}
	}
	return fmt.Sprintf("1 %d %d %d %d %d %d", g.next, network, host, since, g.perHost, g.now), did
}

func (g *gateRun) leave() (step, did string) {
	t := g.p.waiting[g.r.IntN(len(g.p.waiting))]
	silent := g.r.IntN(2)
	if g.noisy {
		silent = 1
	}
	if silent == 1 {
		g.p.noteSilent(t, g.at(g.now))
	}
	g.p.leave(t, t.network, t.host)
	return fmt.Sprintf("2 %d %d %d", g.ids[t], g.now, silent), "left"
}

func (g *gateRun) step() (step, did string) {
	paces, leaves := []int{0, 0, 100, 1000, 1999, 4000, 15000}, 4
	if g.noisy {
		paces, leaves = []int{0, 100, 500, 1000}, 2
	}
	g.now += paces[g.r.IntN(len(paces))]
	if len(g.p.waiting) > 0 && g.r.IntN(leaves) == 0 {
		step, did = g.leave()
	} else {
		step, did = g.give()
	}
	return step, did + " | " + g.waits()
}

// TestGateMatchesLeanModel runs random pools through the model in spec/gate
// and through the pool of this package, and fails on the first difference.
func TestGateMatchesLeanModel(t *testing.T) {
	seed := *gateSeed
	if seed == 0 {
		seed = uint64(time.Now().UnixNano())
	}
	t.Logf("seed %d", seed)
	r := rand.New(rand.NewPCG(seed, 1))
	model := exec.Command(*gateBin)
	in, err := model.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := model.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := model.Start(); err != nil {
		t.Fatalf("start the model, build it with lake build in spec/gate: %v", err)
	}
	defer func() { _ = model.Wait() }()
	defer in.Close()
	answers := bufio.NewScanner(out)
	said := map[string]int{}
	for range *gatePools {
		room := 1 + r.IntN(6)
		g := &gateRun{r: r, p: newPool(room), perHost: 1 + r.IntN(3), noisy: r.IntN(2) == 0, ids: map[*ticket]int{}}
		steps, did := []string{fmt.Sprint("0 ", room)}, []string{"new"}
		for range gateSteps {
			s, d := g.step()
			steps, did = append(steps, s), append(did, d)
			word, _, _ := strings.Cut(d, " ")
			said[word]++
		}
		if _, err := io.WriteString(in, strings.Join(steps, "\n")+"\n3\n"); err != nil {
			t.Fatal(err)
		}
		for i := range steps {
			if !answers.Scan() {
				t.Fatalf("the model stopped: %v", answers.Err())
			}
			if got := strings.TrimSpace(answers.Text()); got != strings.TrimSpace(did[i]) {
				t.Fatalf("seed %d: after these steps the Go code says %q and the model %q:\n%s", seed, did[i], got, strings.Join(steps[:i+1], "\n"))
			}
		}
	}
	t.Logf("%d steps: %v", *gatePools*gateSteps, said)
	for _, word := range []string{"room", "evict", "refuse", "left"} {
		if said[word] == 0 {
			t.Errorf("no step ended with %q, so the test does not reach it", word)
		}
	}
}
