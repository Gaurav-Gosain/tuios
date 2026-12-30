package relay

import (
	"bufio"
	"bytes"
	"errors"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"tuios.dev/trp/transport"
)

// AllowList is the allow file of a relay: the node ids of its machines. The
// file holds one node id per line. A # starts a comment, and blank lines
// are skipped. The list reads the file again when it changes, at most once a
// second, so an edit takes effect without a restart.
type AllowList struct {
	path string
	// Logf, when set, gets one line for each change of the list and for a
	// file that the list cannot read. The list then stays as it was.
	Logf func(format string, args ...any)

	mu      sync.Mutex
	fault   string
	nodes   map[transport.NodeID]bool
	mod     time.Time
	size    int64
	checked time.Time
}

// LoadAllowList reads the allow file at path.
func LoadAllowList(path string) (*AllowList, error) {
	a := &AllowList{path: path}
	if err := a.reload(); err != nil {
		return nil, err
	}
	a.checked = time.Now()
	return a, nil
}

// Len is the number of node ids in the list.
func (a *AllowList) Len() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.nodes)
}

// Allowed reports whether node is in the list.
func (a *AllowList) Allowed(node transport.NodeID) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if now := time.Now(); now.Sub(a.checked) >= time.Second {
		a.checked = now
		st, err := os.Stat(a.path)
		if err == nil && (!st.ModTime().Equal(a.mod) || st.Size() != a.size) {
			if err = a.reloadLocked(); err == nil {
				a.logf("the allow file has %d machines now", len(a.nodes))
			}
		}
		a.noteLocked(err)
	}
	return a.nodes[node]
}

func (a *AllowList) logf(format string, args ...any) {
	if a.Logf != nil {
		a.Logf("relay: "+format, args...)
	}
}

func (a *AllowList) noteLocked(err error) {
	fault := ""
	if err != nil {
		fault = err.Error()
	}
	if fault != a.fault && fault != "" {
		a.logf("cannot read the allow file, so the old list stays: %s", fault)
	}
	a.fault = fault
}

func (a *AllowList) reload() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.reloadLocked()
}

func (a *AllowList) reloadLocked() error {
	st, err := os.Stat(a.path)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(a.path)
	if err != nil {
		return err
	}
	nodes, err := ParseAllowList(data)
	if err != nil {
		return err
	}
	a.nodes, a.mod, a.size = nodes, st.ModTime(), st.Size()
	return nil
}

// ParseAllowList reads the text of an allow file. A line that is not a node
// id is an error that names the line.
func ParseAllowList(data []byte) (map[transport.NodeID]bool, error) {
	nodes := map[transport.NodeID]bool{}
	sc := bufio.NewScanner(bytes.NewReader(data))
	for n := 1; sc.Scan(); n++ {
		line := sc.Text()
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		node, err := transport.ParseNodeID(line)
		if err != nil {
			return nil, errors.New("line " + strconv.Itoa(n) + ": " + err.Error())
		}
		nodes[node] = true
	}
	return nodes, sc.Err()
}
