package cell

// Link is a hyperlink: the URI and the optional id of OSC 8.
type Link struct{ URI, ID string }

const (
	maxStyles   = 1 << 16
	maxClusters = 1 << 20
	maxLinks    = 1 << 16
)

// Table interns styles, grapheme clusters and hyperlinks. Buffers that are
// diffed or blitted into each other share one Table. A Table is not safe for
// concurrent use.
type Table struct {
	styles   []Style
	styleIdx map[Style]uint16

	clusters   []string
	clusterIdx map[string]uint32

	links   []Link
	linkIdx map[Link]uint32

	sgrMemo map[sgrKey]uint16

	gen  uint32
	full bool
}

// NewTable returns a table with the default style as id 0.
func NewTable() *Table {
	t := &Table{}
	t.init()
	return t
}

func (t *Table) init() {
	t.styles = append(t.styles[:0], Style{})
	if t.styleIdx == nil {
		t.styleIdx = make(map[Style]uint16, 64)
	}
	t.styleIdx[Style{}] = 0
	t.links = append(t.links[:0], Link{})
	if t.linkIdx == nil {
		t.linkIdx = make(map[Link]uint32)
	}
	if t.clusterIdx == nil {
		t.clusterIdx = make(map[string]uint32)
	}
}

// Style returns the id of s, adding it when it is new. When the table is
// full it returns 0 and Full reports true until Reset.
func (t *Table) Style(s Style) uint16 {
	if id, ok := t.styleIdx[s]; ok {
		return id
	}
	if len(t.styles) >= maxStyles {
		t.full = true
		return 0
	}
	id := uint16(len(t.styles))
	t.styles = append(t.styles, s)
	t.styleIdx[s] = id
	return id
}

// StyleOf returns the style with id.
func (t *Table) StyleOf(id uint16) Style {
	if int(id) < len(t.styles) {
		return t.styles[id]
	}
	return Style{}
}

func (t *Table) style(id uint16) *Style {
	if int(id) < len(t.styles) {
		return &t.styles[id]
	}
	return &t.styles[0]
}

// Styles returns how many styles the table holds.
func (t *Table) Styles() int { return len(t.styles) }

// Cluster returns the id of the grapheme cluster g.
func (t *Table) Cluster(g string) uint32 {
	if id, ok := t.clusterIdx[g]; ok {
		return id
	}
	if len(t.clusters) >= maxClusters {
		t.full = true
		return 0
	}
	id := uint32(len(t.clusters))
	t.clusters = append(t.clusters, g)
	t.clusterIdx[g] = id
	return id
}

// ClusterOf returns the cluster with id.
func (t *Table) ClusterOf(id uint32) string {
	if int(id) < len(t.clusters) {
		return t.clusters[id]
	}
	return ""
}

// Link returns the id of a hyperlink. An empty URI is no link, id 0.
func (t *Table) Link(uri, id string) uint32 {
	if uri == "" {
		return 0
	}
	l := Link{uri, id}
	if i, ok := t.linkIdx[l]; ok {
		return i
	}
	if len(t.links) >= maxLinks {
		t.full = true
		return 0
	}
	i := uint32(len(t.links))
	t.links = append(t.links, l)
	t.linkIdx[l] = i
	return i
}

// LinkOf returns the hyperlink with id.
func (t *Table) LinkOf(id uint32) Link {
	if int(id) < len(t.links) {
		return t.links[id]
	}
	return Link{}
}

// Full reports whether an intern failed because the table is full. Reset
// the table before the next frame, and redraw every buffer that uses it.
func (t *Table) Full() bool { return t.full }

// Gen returns the generation. It changes on every Reset, so a holder of ids
// knows they are stale.
func (t *Table) Gen() uint32 { return t.gen }

// Reset empties the table and starts a new generation. Ids from before are
// no longer valid. An Encoder repaints the whole screen after a Reset.
func (t *Table) Reset() {
	clear(t.styleIdx)
	clear(t.clusterIdx)
	clear(t.linkIdx)
	clear(t.sgrMemo)
	clear(t.clusters)
	t.clusters = t.clusters[:0]
	t.gen++
	t.full = false
	t.init()
}
