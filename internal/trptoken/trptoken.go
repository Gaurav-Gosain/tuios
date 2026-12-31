// Package trptoken keeps the agent tokens of the TRP server of tuios. An
// agent token lets an agent or a script on another machine use TRP with no
// SSH key of the user, and only for what its scopes name, until it expires or
// the person revokes it.
//
// The daemon makes and revokes tokens, and the TRP server checks them. Both
// use the same file under trpinfo.Dir. The file holds the SHA-256 of each
// secret, never the secret.
package trptoken

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/Gaurav-Gosain/tuios/internal/atomicfile"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
	"github.com/Gaurav-Gosain/tuios/internal/trpinfo"
)

// Prefix starts every token, so a person and a secret scanner can tell one.
const Prefix = "tt1_"

// The streams a token can name. A stream reaches past the pane grants, so a
// token gets one only when it names it.
const (
	// StreamAttach attaches a full tuios client: every pane of every session.
	// It needs the admin grant.
	StreamAttach = "attach"
	// StreamTransfer copies files under the folders of this token.
	StreamTransfer = "transfer"
	// StreamForward reaches a TCP port on the loopback of the server with
	// tuios connect --forward. Ports limits it to some ports. With no
	// ports it reaches every port, as an SSH key does, so it needs the
	// admin grant.
	StreamForward = "forward"
)

// StreamNames is every stream, in the order they are documented.
var StreamNames = []string{StreamAttach, StreamTransfer, StreamForward}

// Limits of a token.
const (
	DefaultTTL = time.Hour
	MinTTL     = time.Minute
	MaxTTL     = 30 * 24 * time.Hour
	MaxTokens  = 256
	MaxLabel   = 64
	MaxPanes   = 16
	MaxPorts   = 16
)

// Record is one token, as the file keeps it.
type Record struct {
	FilesRoots []string `json:"files_roots,omitempty"`
	ID         string   `json:"id"`
	// Hash is the hex SHA-256 of the secret part of the token.
	Hash  string `json:"hash"`
	Label string `json:"label"`
	// Grants are pane grants, as config.PaneGrantNames names them. The
	// daemon holds every verb and event of the token to them.
	Grants []string `json:"grants,omitempty"`
	// Streams are the streams of StreamNames the token may open.
	Streams []string `json:"streams,omitempty"`
	// SessionID binds the grants to one session, by id, so a rename or a
	// new session with the old name changes nothing. Empty for none.
	SessionID string `json:"session_id,omitempty"`
	// Session is the name of the session when the token was made, for a
	// person to read.
	Session string `json:"session,omitempty"`
	// Panes are the only panes the token may type into, by id. Empty for
	// the panes the grants reach.
	Panes []string `json:"panes,omitempty"`
	// Ports are the only ports a forward of the token may reach. Empty for
	// every port, which only a token with admin may have.
	Ports   []int     `json:"ports,omitempty"`
	Created time.Time `json:"created"`
	Expires time.Time `json:"expires"`
}

// Expired reports whether r is no longer valid at now.
func (r Record) Expired(now time.Time) bool { return !now.Before(r.Expires) }

// Scopes are the scopes Welcome carries for r: each grant, each stream as
// "stream:NAME", the session as "session:ID", each pane as "pane:ID" and
// each port as "port:N".
func (r Record) Scopes() []string {
	out := slices.Clone(r.Grants)
	for _, s := range r.Streams {
		out = append(out, "stream:"+s)
	}
	if r.SessionID != "" {
		out = append(out, "session:"+r.SessionID)
	}
	for _, p := range r.Panes {
		out = append(out, "pane:"+p)
	}
	for _, p := range r.Ports {
		out = append(out, "port:"+strconv.Itoa(p))
	}
	return out
}

// Has reports whether r names stream.
func (r Record) Has(stream string) bool { return slices.Contains(r.Streams, stream) }

// Spec is what a new token allows.
type Spec struct {
	FilesRoots []string
	Label      string
	Grants     []string
	Streams    []string
	SessionID  string
	Session    string
	Panes      []string
	// Ports limit the forward stream to these ports.
	Ports []int
	// TTL is how long the token lives. Zero is DefaultTTL.
	TTL time.Duration
}

// Errors of a check. A caller shows them to the person, and never says more
// to a client than that the token is not valid.
var (
	ErrNoScope   = errors.New("the token names no grant and no stream, so it would grant nothing")
	ErrMalformed = errors.New("this is not a tuios agent token")
	ErrUnknown   = errors.New("the token is unknown or was revoked")
	ErrExpired   = errors.New("the token expired")
	ErrStore     = errors.New("the token file cannot be read, so no token is accepted")
)

// Validate checks spec and returns it in canonical form: grants and streams
// in documented order, without repeats.
func Validate(spec Spec) (Spec, error) {
	named := sortx.DeleteFunc(slices.Clone(spec.Grants), func(g string) bool { return strings.EqualFold(strings.TrimSpace(g), "none") })
	grants, unknown := config.CanonicalPaneGrants(named)
	if len(unknown) > 0 {
		return spec, errfmt.Errorf("unknown grant %q (allowed: %s)", unknown[0], strings.Join(config.PaneGrantNames, ", "))
	}
	streams := []string{}
	for _, s := range spec.Streams {
		s = strings.ToLower(strings.TrimSpace(s))
		if !slices.Contains(StreamNames, s) {
			return spec, errfmt.Errorf("unknown stream %q (allowed: %s)", s, strings.Join(StreamNames, ", "))
		}
		if !slices.Contains(streams, s) {
			streams = append(streams, s)
		}
	}
	sortx.SortFunc(streams, func(a, b string) int { return slices.Index(StreamNames, a) - slices.Index(StreamNames, b) })
	spec.Grants, spec.Streams = grants, streams
	if len(grants) == 0 && len(streams) == 0 {
		return spec, ErrNoScope
	}
	admin := slices.Contains(grants, config.PaneGrantAdmin)
	if slices.Contains(streams, StreamAttach) && !admin {
		return spec, errors.New("the stream attach reaches past the grants, so it needs the admin grant")
	}
	if slices.Contains(streams, StreamTransfer) {
		roots, err := FileFolders(spec.FilesRoots)
		if err != nil {
			return spec, err
		}
		spec.FilesRoots = roots
	} else if len(spec.FilesRoots) > 0 {
		return spec, errors.New("Folders need the transfer stream. Select transfer.")
	}
	ports, err := validPorts(spec.Ports, slices.Contains(streams, StreamForward), admin)
	if err != nil {
		return spec, err
	}
	spec.Ports = ports
	if admin && (spec.SessionID != "" || len(spec.Panes) > 0) {
		return spec, errors.New("admin reaches every session, so a token with admin cannot be bound to a session or to panes")
	}
	if len(grants) > 0 && !admin && spec.SessionID == "" {
		return spec, errors.New("a grant other than admin reaches the session of its holder, as for a pane: give the token a session")
	}
	if len(spec.Panes) > 0 {
		if spec.SessionID == "" {
			return spec, errors.New("panes must be in the session of the token: give the session too")
		}
		found := false
		for _, g := range grants {
			if g == config.PaneGrantWrite || g == config.PaneGrantFan || g == config.PaneGrantRespond {
				found = true
				break
			}
		}
		if !found {
			return spec, errors.New("panes limit what the token types into, so give it write, fan or respond")
		}
		if len(spec.Panes) > MaxPanes {
			return spec, errfmt.Errorf("a token names at most %d panes", MaxPanes)
		}
	}
	switch {
	case spec.TTL == 0:
		spec.TTL = DefaultTTL
	case spec.TTL < MinTTL || spec.TTL > MaxTTL:
		return spec, errors.New("the expiry must be between 1 minute and 30 days")
	}
	spec.Label = strings.TrimSpace(spec.Label)
	if len(spec.Label) > MaxLabel || strings.IndexFunc(spec.Label, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
		return spec, errfmt.Errorf("the label must be printable text of at most %d bytes", MaxLabel)
	}
	return spec, nil
}

func validPorts(ports []int, forward, admin bool) ([]int, error) {
	if len(ports) > 0 && !forward {
		return nil, errors.New("ports need the stream forward: they limit the ports a forward reaches")
	}
	if forward && len(ports) == 0 && !admin {
		return nil, errors.New("the stream forward with no ports reaches every port of the server, so it needs the admin grant: give the ports it may reach")
	}
	out := make([]int, 0, len(ports))
	for _, p := range ports {
		if p < 1 || p > 65535 {
			return nil, errfmt.Errorf("port %d is not a number from 1 to 65535", p)
		}
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	if len(out) > MaxPorts {
		return nil, errfmt.Errorf("a token names at most %d ports", MaxPorts)
	}
	slices.Sort(out)
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// ParseTTL reads an expiry such as "30m", "8h" or "7d".
func ParseTTL(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	if n, ok := strings.CutSuffix(s, "d"); ok {
		days, err := strconv.Atoi(n)
		if err != nil || days <= 0 {
			return 0, errfmt.Errorf("%q is not an expiry such as 30m, 8h or 7d", s)
		}
		return time.Duration(days) * 24 * time.Hour, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return 0, errfmt.Errorf("%q is not an expiry such as 30m, 8h or 7d", s)
	}
	return d, nil
}

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

const (
	idLen     = 10
	secretLen = 32
)

func encode(b []byte) string { return strings.ToLower(b32.EncodeToString(b)) }

func hashOf(secret []byte) string {
	h := sha256.Sum256(secret)
	return hex.EncodeToString(h[:])
}

// DefaultPath is the token file of this user.
func DefaultPath() string { return filepath.Join(trpinfo.Dir(), "tokens.json") }

// Store is the token file. It reads the file on each load and parses it
// again when its bytes change. Only the daemon writes it.
type Store struct {
	Path string

	raw  []byte
	recs []Record
	err  error
}

var writeMu sync.Mutex

// Open returns the store of this user. Every Store of the process takes one
// lock around a load and a save, so a create and a revoke at once cannot write
// over each other.
func Open() *Store { return &Store{Path: DefaultPath()} }

type file struct {
	Tokens []Record `json:"tokens"`
}

func (s *Store) load() ([]Record, error) {
	data, err := os.ReadFile(s.Path)
	if errors.Is(err, fs.ErrNotExist) {
		s.raw, s.recs, s.err = nil, nil, nil
		return nil, nil
	}
	if err != nil {
		s.raw = nil
		return nil, ErrStore
	}
	if s.raw != nil && bytes.Equal(data, s.raw) {
		return s.recs, s.err
	}
	s.raw = data
	var f file
	if err := jsonx.Unmarshal(data, &f); err != nil {
		s.recs, s.err = nil, ErrStore
		return nil, ErrStore
	}
	s.recs, s.err = f.Tokens, nil
	return s.recs, nil
}

func (s *Store) save(recs []Record) error {
	data, err := jsonx.Marshal(file{Tokens: recs})
	if err != nil {
		return err
	}
	if err := atomicfile.WritePrivate(s.Path, data, true); err != nil {
		return err
	}
	s.raw = nil
	return nil
}

func live(recs []Record, now time.Time) []Record {
	out := make([]Record, 0, len(recs))
	for _, r := range recs {
		if !r.Expired(now) {
			out = append(out, r)
		}
	}
	return out
}

// Create makes a token for spec and returns the token, which only the caller
// sees, and its record. It drops expired records from the file.
func (s *Store) Create(spec Spec, now time.Time) (string, Record, error) {
	spec, err := Validate(spec)
	if err != nil {
		return "", Record{}, err
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	recs, err := s.load()
	if err != nil {
		return "", Record{}, err
	}
	recs = live(recs, now)
	if len(recs) >= MaxTokens {
		return "", Record{}, errfmt.Errorf("there are %d live tokens, the most the server keeps: revoke some first", len(recs))
	}
	idb := make([]byte, idLen)
	secret := make([]byte, secretLen)
	if _, err := rand.Read(idb); err != nil {
		return "", Record{}, err
	}
	if _, err := rand.Read(secret); err != nil {
		return "", Record{}, err
	}
	id := encode(idb)
	label := spec.Label
	if label == "" {
		label = "token " + id[:6]
	}
	rec := Record{
		ID: id, Hash: hashOf(secret), Label: label,
		Grants: spec.Grants, Streams: spec.Streams, FilesRoots: spec.FilesRoots,
		SessionID: spec.SessionID, Session: spec.Session, Panes: slices.Clone(spec.Panes),
		Ports:   slices.Clone(spec.Ports),
		Created: now.UTC().Truncate(time.Second), Expires: now.Add(spec.TTL).UTC().Truncate(time.Second),
	}
	if err := s.save(append(recs, rec)); err != nil {
		return "", Record{}, err
	}
	return Prefix + id + "_" + encode(secret), rec, nil
}

// List returns the tokens that have not expired, oldest first.
func (s *Store) List(now time.Time) ([]Record, error) {
	writeMu.Lock()
	defer writeMu.Unlock()
	recs, err := s.load()
	if err != nil {
		return nil, err
	}
	return live(recs, now), nil
}

// Revoke removes the token with id. It reports whether one was there.
func (s *Store) Revoke(id string) (bool, error) {
	writeMu.Lock()
	defer writeMu.Unlock()
	recs, err := s.load()
	if err != nil {
		return false, err
	}
	i := -1
	for idx, r := range recs {
		if r.ID == id {
			i = idx
			break
		}
	}
	if i < 0 {
		return false, nil
	}
	return true, s.save(slices.Delete(slices.Clone(recs), i, i+1))
}

// Parse splits a token into its id and its secret.
func Parse(tok string) (id string, secret []byte, err error) {
	rest, ok := strings.CutPrefix(strings.TrimSpace(tok), Prefix)
	if !ok {
		return "", nil, ErrMalformed
	}
	id, sec, ok := strings.Cut(rest, "_")
	if !ok || len(id) != b32.EncodedLen(idLen) || len(sec) != b32.EncodedLen(secretLen) {
		return "", nil, ErrMalformed
	}
	if _, err := b32.DecodeString(strings.ToUpper(id)); err != nil {
		return "", nil, ErrMalformed
	}
	secret, err = b32.DecodeString(strings.ToUpper(sec))
	if err != nil || encode(secret) != sec {
		return "", nil, ErrMalformed
	}
	return id, secret, nil
}

// Check returns the record of tok when the token is known, its secret
// matches and it has not expired at now. It compares the hash of the secret
// in constant time.
func (s *Store) Check(tok string, now time.Time) (Record, error) {
	id, secret, err := Parse(tok)
	if err != nil {
		return Record{}, err
	}
	r, err := s.Live(id, now)
	if err != nil {
		return Record{}, err
	}
	if subtle.ConstantTimeCompare([]byte(r.Hash), []byte(hashOf(secret))) != 1 {
		return Record{}, ErrUnknown
	}
	return r, nil
}

// Live returns the record with id when it is still there, has not expired
// at now and names a scope. A server calls it to check a live session of the
// token again, after Check let the session in.
func (s *Store) Live(id string, now time.Time) (Record, error) {
	writeMu.Lock()
	recs, err := s.load()
	writeMu.Unlock()
	if err != nil {
		return Record{}, err
	}
	for _, r := range recs {
		if r.ID != id {
			continue
		}
		if r.Expired(now) {
			return Record{}, ErrExpired
		}
		if len(r.Grants) == 0 && len(r.Streams) == 0 {
			return Record{}, ErrNoScope
		}
		return r, nil
	}
	return Record{}, ErrUnknown
}

// FileFolders checks the folders for a transfer stream, including older tokens.
func FileFolders(in []string) ([]string, error) {
	if len(in) == 0 {
		return []string{"~/Downloads/tuios"}, nil
	}
	var out []string
	for _, v := range in {
		v = strings.TrimSpace(v)
		if !(v == "~" || strings.HasPrefix(v, "~/") || filepath.IsAbs(v)) || strings.IndexFunc(v, unicode.IsControl) >= 0 || slices.Contains(strings.Split(filepath.ToSlash(v), "/"), "..") {
			return nil, errors.New("Use a full folder path or start it with ~/ and omit ..")
		}
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out, nil
}

// SetFolders changes the folders for subsequent transfers without changing the token.
func (s *Store) SetFolders(id string, folders []string, now time.Time) (Record, error) {
	roots, err := FileFolders(folders)
	if err != nil {
		return Record{}, err
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	recs, err := s.load()
	if err != nil {
		return Record{}, err
	}
	next := live(recs, now)
	for i, r := range next {
		if r.ID == id && r.Has(StreamTransfer) {
			next[i].FilesRoots = roots
			return next[i], s.save(next)
		}
	}
	return Record{}, errors.New("This token cannot transfer files. Select a live token with the transfer stream.")
}
