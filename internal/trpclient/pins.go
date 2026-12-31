package trpclient

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"tuios.dev/trp/transport"

	"github.com/Gaurav-Gosain/tuios/internal/atomicfile"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/trpinfo"
)

// DefaultPort is the port of a tuios:// URI that names none.
const DefaultPort = 7878

// Target is a parsed tuios:// URI.
type Target struct {
	// Host and Port name the server.
	Host string
	Port int
	// Session is the session to attach, or empty for the default.
	Session string
	// Path is the rest of the URI after the session, for tuios cp.
	Path string
	// Node is set when the host part is a node id. Host and Port then name
	// no server until ResolveNode fills them from known_nodes.
	Node transport.NodeID
	// Pin is the pin the URI gives with ?pin=, or zero when it gives none.
	Pin transport.Pin
}

// Addr is the host:port of the server.
func (t Target) Addr() string { return net.JoinHostPort(t.Host, strconv.Itoa(t.Port)) }

// DialAddr is Addr, or "" when no address is known for the node.
func (t Target) DialAddr() string {
	if t.Host == "" {
		return ""
	}
	return t.Addr()
}

// Name names the server: its address, or its node id when no address is known.
func (t Target) Name() string {
	if t.Host == "" {
		return t.Node.String()
	}
	return t.Addr()
}

// IsURI reports whether s is a tuios:// URI.
func IsURI(s string) bool { return strings.HasPrefix(s, "tuios://") }

// ParseURI reads tuios://host[:port]/session[?pin=SHA256:...]. For tuios cp, the part after
// the host is a path: tuios://host/PATH names PATH in the home folder of the
// server user, and tuios://host//PATH the absolute path /PATH.
func ParseURI(s string) (Target, error) {
	if !IsURI(s) {
		return Target{}, errfmt.Errorf("%q is not a tuios:// URI", s)
	}
	u, err := url.Parse(s)
	if err != nil {
		return Target{}, errfmt.Errorf("%q is not a valid tuios:// URI: %w", s, err)
	}
	if u.User != nil || u.Fragment != "" {
		return Target{}, errfmt.Errorf("a tuios:// URI has only a host, a port, a session and a pin: %q", s)
	}
	t := Target{Host: u.Hostname(), Port: DefaultPort}
	if u.RawQuery != "" {
		q, err := url.ParseQuery(strings.ReplaceAll(u.RawQuery, "+", "%2B"))
		if err != nil || len(q) != 1 || len(q["pin"]) != 1 {
			return Target{}, errfmt.Errorf("a tuios:// URI takes only ?pin=SHA256:... after the session: %q", s)
		}
		pin, err := transport.ParsePin(q.Get("pin"))
		if err != nil {
			return Target{}, errfmt.Errorf("the pin in %q is not valid. A pin is SHA256: and 43 base64 characters, as 'tuios server pin' prints it", s)
		}
		t.Pin = pin
	}
	if t.Host == "" {
		return Target{}, errfmt.Errorf("%q names no host", s)
	}
	if looksLikeNode(t.Host) {
		n, err := transport.ParseNodeID(strings.ToLower(t.Host))
		if err != nil || n.IsZero() {
			return Target{}, errfmt.Errorf("%q has a host part of 52 base32 characters, but it is not a valid node id", s)
		}
		if u.Port() != "" {
			return Target{}, errfmt.Errorf("%q has a node id and a port. A tuios:// URI with a node id has no port", s)
		}
		t.Node, t.Host, t.Port = n, n.String(), 0
	}
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n <= 0 || n > 65535 {
			return Target{}, errfmt.Errorf("%q has a port that is not valid", s)
		}
		t.Port = n
	}
	rest := strings.TrimPrefix(u.Path, "/")
	t.Path = rest
	if strings.HasPrefix(rest, "/") {
		t.Path = rest
	}
	t.Session = rest
	if strings.Contains(rest, "/") {
		t.Session = ""
	}
	return t, nil
}

func looksLikeNode(host string) bool {
	if len(host) != transport.NodeIDLen {
		return false
	}
	for _, c := range strings.ToLower(host) {
		if (c < 'a' || c > 'z') && (c < '2' || c > '7') {
			return false
		}
	}
	return true
}

const pinsName = "known_pins"

func pinsPath() string { return filepath.Join(trpinfo.Dir(), pinsName) }

// LookupPin returns the pin kept for addr.
func LookupPin(addr string) (transport.Pin, bool, error) {
	pins, err := readPins()
	if err != nil {
		return transport.Pin{}, false, err
	}
	p, ok := pins[addr]
	return p, ok, nil
}

// ErrPinChanged reports a pin for an address that already has another pin.
var ErrPinChanged = errors.New("the server has another key than the one kept for it")

// CheckPin refuses a pin for addr that is not the pin kept for it. A client
// calls it before it dials, so a pin in a link or on the command line never
// replaces a kept pin and never sends the client to another server.
func CheckPin(addr string, pin transport.Pin) error {
	old, ok, err := LookupPin(addr)
	if err != nil {
		return err
	}
	if ok && old != pin {
		return errfmt.Errorf("%w: %s keeps %s, and the address gives %s. Run 'tuios connect --forget %s' when you trust the new key", ErrPinChanged, addr, old, pin, addr)
	}
	return nil
}

// SavePin keeps pin for addr. It refuses to replace another pin: forget the
// old one first, after you check the new key.
func SavePin(addr string, pin transport.Pin) error {
	pins, err := readPins()
	if err != nil {
		return err
	}
	if old, ok := pins[addr]; ok {
		if old == pin {
			return nil
		}
		return errfmt.Errorf("%w: %s keeps %s, and the server now gives %s. Run 'tuios connect --forget %s' when you trust the new key", ErrPinChanged, addr, old, pin, addr)
	}
	pins[addr] = pin
	return writePins(pins)
}

// ForgetPin drops the pin kept for addr.
func ForgetPin(addr string) (bool, error) {
	pins, err := readPins()
	if err != nil {
		return false, err
	}
	if _, ok := pins[addr]; !ok {
		return false, nil
	}
	delete(pins, addr)
	return true, writePins(pins)
}

func readPins() (map[string]transport.Pin, error) {
	pins := map[string]transport.Pin{}
	f, err := os.Open(pinsPath())
	if errors.Is(err, os.ErrNotExist) {
		return pins, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) != 2 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		p, err := transport.ParsePin(fields[1])
		if err != nil {
			continue
		}
		pins[fields[0]] = p
	}
	return pins, sc.Err()
}

func writePins(pins map[string]transport.Pin) error {
	var b strings.Builder
	b.WriteString("# Pins of TRP servers: an address and the SHA-256 of the server key.\n")
	addrKeys := make([]string, 0, len(pins))
	for k := range pins {
		addrKeys = append(addrKeys, k)
	}
	slices.Sort(addrKeys)
	for _, addr := range addrKeys {
		b.WriteString(addr)
		b.WriteByte(' ')
		b.WriteString(pins[addr].String())
		b.WriteByte('\n')
	}
	if err := os.MkdirAll(trpinfo.Dir(), 0o700); err != nil {
		return err
	}
	return atomicfile.WritePrivate(pinsPath(), []byte(b.String()), true)
}

const nodesName = "known_nodes"

func nodesPath() string { return filepath.Join(trpinfo.Dir(), nodesName) }

// KnownNode is what the client keeps for a node id: the relays the server
// homes on and the last address that reached it. The pin of the node is
// its node id, so known_nodes does not store it again. A line of
// known_nodes is "NODE RELAYS [ADDR]", where RELAYS is a comma-separated
// list of relay URLs, or "-" for none. A URL with a comma starts with
// "!" and uses query escaping in this file.
type KnownNode struct {
	Node   transport.NodeID
	Relays []string
	Addr   string
}

// LookupNode returns what is kept for node.
func LookupNode(node transport.NodeID) (KnownNode, bool, error) {
	nodes, err := readNodes()
	if err != nil {
		return KnownNode{}, false, err
	}
	k, ok := nodes[node]
	return k, ok, nil
}

// SaveNode keeps k. Call it only with a node id that a Welcome gave and the
// session checked against the pin: the node id is then the key that the
// pin already proved, so this needs no new trust. A k with no relays keeps
// the relays already kept for the node, and a k with no address keeps the
// address already kept.
func SaveNode(k KnownNode) error {
	nodes, err := readNodes()
	if err != nil {
		return err
	}
	old, ok := nodes[k.Node]
	if k.Relays == nil && ok {
		k.Relays = old.Relays
	}
	if k.Addr == "" && ok {
		k.Addr = old.Addr
	}
	if ok && old.Addr == k.Addr && slices.Equal(old.Relays, k.Relays) {
		return nil
	}
	nodes[k.Node] = k
	return writeNodes(nodes)
}

// ForgetNode drops the line of node and its relay ticket.
func ForgetNode(node transport.NodeID) (bool, error) {
	nodes, err := readNodes()
	if err != nil {
		return false, err
	}
	if _, ok := nodes[node]; !ok {
		return false, nil
	}
	delete(nodes, node)
	if err := writeNodes(nodes); err != nil {
		return true, err
	}
	return true, dropTickets(node)
}

const ticketsName = "relay_tickets"

func ticketsPath() string { return filepath.Join(trpinfo.Dir(), ticketsName) }

// LookupTicket returns the relay ticket that the server node gave this
// client, or nil.
func LookupTicket(node transport.NodeID) ([]byte, error) {
	tickets, err := readTickets()
	if err != nil {
		return nil, err
	}
	return tickets[node], nil
}

// SaveTicket keeps the relay ticket that the server node gave in Welcome.
// A newer ticket replaces the older one.
func SaveTicket(node transport.NodeID, ticket []byte) error {
	tickets, err := readTickets()
	if err != nil {
		return err
	}
	if bytes.Equal(tickets[node], ticket) {
		return nil
	}
	tickets[node] = ticket
	return writeTickets(tickets)
}

func dropTickets(nodes ...transport.NodeID) error {
	tickets, err := readTickets()
	if err != nil {
		return err
	}
	n := len(tickets)
	for _, node := range nodes {
		delete(tickets, node)
	}
	if len(tickets) == n {
		return nil
	}
	return writeTickets(tickets)
}

func readTickets() (map[transport.NodeID][]byte, error) {
	tickets := map[transport.NodeID][]byte{}
	b, err := os.ReadFile(ticketsPath())
	if errors.Is(err, os.ErrNotExist) {
		return tickets, nil
	}
	if err != nil {
		return nil, err
	}
	for line := range strings.Lines(string(b)) {
		fields := strings.Fields(line)
		if len(fields) != 2 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		n, err := transport.ParseNodeID(fields[0])
		if err != nil {
			continue
		}
		t, err := base64.RawURLEncoding.DecodeString(fields[1])
		if err != nil {
			continue
		}
		tickets[n] = t
	}
	return tickets, nil
}

func writeTickets(tickets map[transport.NodeID][]byte) error {
	var b strings.Builder
	b.WriteString("# Relay tickets that TRP servers gave this client: the node id of the server and the ticket.\n")
	ids := make([]transport.NodeID, 0, len(tickets))
	for n := range tickets {
		ids = append(ids, n)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })
	for _, n := range ids {
		b.WriteString(n.String())
		b.WriteByte(' ')
		b.WriteString(base64.RawURLEncoding.EncodeToString(tickets[n]))
		b.WriteByte('\n')
	}
	if err := os.MkdirAll(trpinfo.Dir(), 0o700); err != nil {
		return err
	}
	return atomicfile.WritePrivate(ticketsPath(), []byte(b.String()), true)
}

// ForgetNodesAt drops each node whose last address is addr, and returns
// their node ids.
func ForgetNodesAt(addr string) ([]transport.NodeID, error) {
	nodes, err := readNodes()
	if err != nil {
		return nil, err
	}
	var gone []transport.NodeID
	for n, k := range nodes {
		if k.Addr == addr {
			gone = append(gone, n)
			delete(nodes, n)
		}
	}
	if len(gone) == 0 {
		return nil, nil
	}
	if err := dropTickets(gone...); err != nil {
		return nil, err
	}
	return gone, writeNodes(nodes)
}

// ResolveNode fills the host and the port of a node target from
// known_nodes, and returns the pin of the node. With no address kept, the host
// and the port stay empty when a relay is kept for the node or set in the
// config: the client then reaches the node only through relays.
func ResolveNode(t *Target) (transport.Pin, error) {
	k, ok, err := LookupNode(t.Node)
	if err != nil {
		return transport.Pin{}, err
	}
	if !ok || k.Addr == "" {
		relays, err := ConfigRelays()
		if err != nil {
			return transport.Pin{}, err
		}
		if len(k.Relays) > 0 || len(relays) > 0 {
			t.Host, t.Port = "", 0
			return t.Node.Pin(), nil
		}
		return transport.Pin{}, errfmt.Errorf("no address is kept for the node %s. Connect to the server once by its address, or name a relay in [trp.reach]", t.Node)
	}
	h, p, err := net.SplitHostPort(k.Addr)
	if err != nil {
		return transport.Pin{}, errfmt.Errorf("the address %q kept for the node %s is not valid: %w", k.Addr, t.Node, err)
	}
	port, err := strconv.Atoi(p)
	if err != nil || port <= 0 || port > 65535 {
		return transport.Pin{}, errfmt.Errorf("the address %q kept for the node %s has a port that is not valid", k.Addr, t.Node)
	}
	t.Host, t.Port = h, port
	return t.Node.Pin(), nil
}

func readNodes() (map[transport.NodeID]KnownNode, error) {
	nodes := map[transport.NodeID]KnownNode{}
	f, err := os.Open(nodesPath())
	if errors.Is(err, os.ErrNotExist) {
		return nodes, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 || len(fields) > 3 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		n, err := transport.ParseNodeID(fields[0])
		if err != nil {
			continue
		}
		k := KnownNode{Node: n}
		if fields[1] != "-" {
			for raw := range strings.SplitSeq(fields[1], ",") {
				if escaped, ok := strings.CutPrefix(raw, "!"); ok {
					decoded, err := url.QueryUnescape(escaped)
					if err != nil {
						continue
					}
					raw = decoded
				}
				k.Relays = append(k.Relays, raw)
			}
		}
		if len(fields) == 3 {
			k.Addr = fields[2]
		}
		nodes[n] = k
	}
	return nodes, sc.Err()
}

func writeNodes(nodes map[transport.NodeID]KnownNode) error {
	var b strings.Builder
	b.WriteString("# Node ids of TRP servers: the node id, its relays (- for none) and the last address.\n")
	ids := make([]transport.NodeID, 0, len(nodes))
	for n := range nodes {
		ids = append(ids, n)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })
	for _, n := range ids {
		k := nodes[n]
		b.WriteString(n.String())
		b.WriteByte(' ')
		if len(k.Relays) == 0 {
			b.WriteByte('-')
		} else {
			for i, raw := range k.Relays {
				if i > 0 {
					b.WriteByte(',')
				}
				if strings.ContainsAny(raw, ", \t\r\n") {
					raw = "!" + url.QueryEscape(raw)
				}
				b.WriteString(raw)
			}
		}
		if k.Addr != "" {
			b.WriteByte(' ')
			b.WriteString(k.Addr)
		}
		b.WriteByte('\n')
	}
	if err := os.MkdirAll(trpinfo.Dir(), 0o700); err != nil {
		return err
	}
	return atomicfile.WritePrivate(nodesPath(), []byte(b.String()), true)
}
