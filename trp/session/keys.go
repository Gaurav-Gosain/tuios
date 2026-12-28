package session

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// Principal is a client that proved an SSH key, or gave an agent token.
type Principal struct {
	// Key is the proven SSH key. Nil for an agent token.
	Key ssh.PublicKey
	// Fingerprint is the SHA256 fingerprint ssh-keygen prints for Key, or
	// "token:" and Token for an agent token. Welcome carries it.
	Fingerprint string
	// Comment is the comment of the matching authorized_keys line, or the
	// label of an agent token.
	Comment string
	// Token is the id of the agent token. Empty for an SSH key. It never
	// holds the secret part of the token. It must be unique and never reused:
	// a resume token is bound to it, so a reused id would let an old resume
	// token resume the session of the new token. At most 128 bytes.
	Token string
	// Scopes are what an agent token allows. The server application gives
	// them meaning. An agent token with no scope is refused: it would grant
	// nothing. At most 64 scopes of 1 to 64 bytes. Empty for an SSH key.
	Scopes []string
	// Command is the forced command of the authorized_keys line that
	// matched, from its command="..." option. Empty for a line without one
	// and for an agent token. Only an AuthorizedKeys with Commands set
	// returns it, and the server application must then hold the client to
	// what the command allows.
	Command string
}

// Authorizer decides whether a key may use the server. The server asks it
// before it checks the signature, so a key that is not allowed costs no
// signature check. Authorize must not act on the key: the principal is used
// only when the proof also verifies.
type Authorizer interface {
	Authorize(key ssh.PublicKey, remote net.Addr) (Principal, error)
}

// TokenAuthorizer decides whether an agent token may use the server. It
// returns a Principal with Token set to the id of the token and Scopes set
// to what the token allows. It must compare the secret in constant time and
// refuse an expired or revoked token. The id must be unique and never reused.
// It is called again on a resume, so the application must take the scopes of
// the resumed session from ServerSession.Principal, not from the session it
// kept.
type TokenAuthorizer interface {
	AuthorizeToken(token []byte, remote net.Addr) (Principal, error)
}

// ErrTokenRefused reports an agent token the server does not accept.
var ErrTokenRefused = errors.New("trp: the server does not accept this agent token")

// ErrNotAuthorized reports a key the server does not accept.
var ErrNotAuthorized = errors.New("trp: this key is not in authorized_keys")

// ErrKeysUnreadable reports that the server could not read authorized_keys,
// so it cannot tell whether a key is in it. It wraps ErrNotAuthorized and has
// the same text, because the client gets that text.
var ErrKeysUnreadable error = keysUnreadable{}

type keysUnreadable struct{}

func (keysUnreadable) Error() string { return ErrNotAuthorized.Error() }

func (keysUnreadable) Unwrap() error { return ErrNotAuthorized }

var allowedKeyOptions = map[string]bool{
	"no-agent-forwarding": true,
	"no-x11-forwarding":   true,
	"no-user-rc":          true,
}

// AuthorizedKeys is an Authorizer backed by an OpenSSH authorized_keys file.
// It reads the file again when its size or time changes.
type AuthorizedKeys struct {
	Path string
	// Commands takes a line with a command="..." option, and with the
	// restrict, no-pty and no-port-forwarding options that go with it, and
	// puts the command in Principal.Command. Without it, such a line refuses
	// its key, because the server would give the key more than the line
	// allows.
	//
	// Only the first line that holds a key counts, as in sshd. When that
	// line has an option the server does not apply, such as from= or
	// expiry-time=, the key is refused, even where sshd would skip the line
	// and take a later one. A later line never grants a key more than its
	// first line. The server splits a line as sshd does. A line that sshd
	// cannot read refuses every key it names, so a typing mistake in a
	// restricted line never leaves the key to a wider one.
	Commands bool

	mu   sync.Mutex
	raw  []byte
	keys []authorizedKey
}

type authorizedKey struct {
	blob    []byte
	comment string
	command string
	refused bool
}

var commandKeyOptions = map[string]bool{
	"restrict":           true,
	"no-pty":             true,
	"no-port-forwarding": true,
}

const maxAuthorizedKeys = 1 << 20

func parseAuthorizedKeys(data []byte, commands bool) []authorizedKey {
	var out []authorizedKey
	for line := range bytes.SplitSeq(data, []byte{'\n'}) {
		line, _, _ = bytes.Cut(line, []byte{0})
		line = bytes.TrimLeft(line, " \t")
		if len(line) == 0 || line[0] == '#' {
			continue
		}
		pub, comment, opts, ok := readKeyLine(line)
		if !ok {
			for _, blob := range keysInLine(line) {
				out = append(out, authorizedKey{blob: blob, refused: true})
			}
			continue
		}
		if _, isCert := pub.(*ssh.Certificate); isCert {
			continue
		}
		k, ok := lineOptions(opts, commands)
		if !ok {
			k = authorizedKey{refused: true}
		}
		k.blob, k.comment = pub.Marshal(), comment
		out = append(out, k)
	}
	return out
}

func readKeyLine(line []byte) (ssh.PublicKey, string, []string, bool) {
	if pub, comment, ok := readKey(line); ok {
		return pub, comment, nil, true
	}
	opts, rest := cutOptions(line)
	pub, comment, ok := readKey(bytes.TrimLeft(rest, " \t"))
	return pub, comment, opts, ok
}

func cutOptions(line []byte) ([]string, []byte) {
	var opts []string
	add := func(o []byte) {
		if len(o) > 0 {
			opts = append(opts, string(o))
		}
	}
	quoted, start := false, 0
	for i := 0; i < len(line); i++ {
		switch c := line[i]; {
		case c == '\\' && i+1 < len(line) && line[i+1] == '"':
			i++
		case c == '"':
			quoted = !quoted
		case quoted:
		case c == ',':
			add(line[start:i])
			start = i + 1
		case c == ' ' || c == '\t':
			add(line[start:i])
			return opts, line[i:]
		}
	}
	return opts, nil
}

func readKey(s []byte) (ssh.PublicKey, string, bool) {
	name, rest := cutBlank(s)
	enc, comment := cutBlank(bytes.TrimLeft(rest, " \t"))
	enc = bytes.Map(func(r rune) rune {
		if r == '\v' || r == '\f' || r == '\r' {
			return -1
		}
		return r
	}, enc)
	blob := make([]byte, base64.StdEncoding.DecodedLen(len(enc)))
	n, err := base64.StdEncoding.Strict().Decode(blob, enc)
	if err != nil {
		return nil, "", false
	}
	pub, err := ssh.ParsePublicKey(blob[:n])
	if err != nil || string(name) != pub.Type() {
		return nil, "", false
	}
	return pub, string(bytes.TrimSpace(comment)), true
}

func cutBlank(s []byte) ([]byte, []byte) {
	if i := bytes.IndexAny(s, " \t"); i >= 0 {
		return s[:i], s[i:]
	}
	return s, nil
}

func lineOptions(opts []string, commands bool) (authorizedKey, bool) {
	var k authorizedKey
	var extra, seen bool
	for _, o := range opts {
		lo := strings.ToLower(o)
		switch {
		case allowedKeyOptions[lo]:
		case commands && commandKeyOptions[lo]:
			extra = true
		case commands && strings.HasPrefix(lo, "command="):
			if seen {
				return k, false
			}
			cmd, ok := unquoteOption(o[len("command="):])
			if !ok || cmd == "" {
				return k, false
			}
			k.command, seen = cmd, true
		default:
			return k, false
		}
	}
	if extra && !seen {
		return k, false
	}
	return k, true
}

func keysInLine(line []byte) [][]byte {
	var out [][]byte
	for f := range bytes.FieldsSeq(line) {
		blob := make([]byte, base64.StdEncoding.DecodedLen(len(f)))
		n, err := base64.StdEncoding.Decode(blob, f)
		if err != nil {
			continue
		}
		if pub, err := ssh.ParsePublicKey(blob[:n]); err == nil {
			out = append(out, pub.Marshal())
		}
	}
	return out
}

func unquoteOption(v string) (string, bool) {
	if len(v) < 2 || v[0] != '"' || v[len(v)-1] != '"' {
		return "", false
	}
	v = v[1 : len(v)-1]
	var b strings.Builder
	for i := 0; i < len(v); i++ {
		switch {
		case v[i] == '"':
			return "", false
		case v[i] == '\\' && i+1 < len(v) && v[i+1] == '"':
			i++
		}
		b.WriteByte(v[i])
	}
	return b.String(), true
}

func (a *AuthorizedKeys) load() ([]authorizedKey, error) {
	st, err := os.Stat(a.Path)
	if err != nil {
		return nil, err
	}
	if st.Size() > maxAuthorizedKeys {
		return nil, errors.New("trp: authorized_keys is too large")
	}
	data, err := os.ReadFile(a.Path)
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.raw != nil && bytes.Equal(data, a.raw) {
		return a.keys, nil
	}
	a.keys, a.raw = parseAuthorizedKeys(data, a.Commands), data
	return a.keys, nil
}

// Authorize accepts key when the first line of the file that holds it is a
// line the server can apply.
func (a *AuthorizedKeys) Authorize(key ssh.PublicKey, _ net.Addr) (Principal, error) {
	keys, err := a.load()
	if err != nil {
		return Principal{}, ErrKeysUnreadable
	}
	blob := key.Marshal()
	for _, k := range keys {
		if subtle.ConstantTimeCompare(k.blob, blob) == 1 {
			if k.refused {
				return Principal{}, ErrNotAuthorized
			}
			return Principal{Key: key, Fingerprint: ssh.FingerprintSHA256(key), Comment: k.comment, Command: k.command}, nil
		}
	}
	return Principal{}, ErrNotAuthorized
}

// Holds reports whether the key that t was minted for may still sign in.
func (a *AuthorizedKeys) Holds(t Token) bool {
	keys, err := a.load()
	if err != nil {
		return false
	}
	for _, k := range keys {
		if sha256.Sum256(k.blob) == t.KeyHash {
			return !k.refused
		}
	}
	return false
}

// DefaultAuthorizedKeys is the current user's ~/.ssh/authorized_keys.
func DefaultAuthorizedKeys() (*AuthorizedKeys, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	return &AuthorizedKeys{Path: filepath.Join(home, ".ssh", "authorized_keys")}, nil
}

// LoadSigners returns the keys a client can prove: every key of the running
// ssh-agent, then the unencrypted default key files in ~/.ssh. A key file
// with a passphrase is skipped: load it into ssh-agent instead.
func LoadSigners() ([]ssh.Signer, func(), error) {
	var signers []ssh.Signer
	cleanup := func() {}
	if sock := os.Getenv("SSH_AUTH_SOCK"); sock != "" {
		if c, err := net.Dial("unix", sock); err == nil {
			if s, err := agent.NewClient(c).Signers(); err == nil {
				signers = append(signers, s...)
			}
			cleanup = func() { _ = c.Close() }
		}
	}
	home, err := os.UserHomeDir()
	if err == nil {
		for _, name := range []string{"id_ed25519", "id_ecdsa", "id_rsa"} {
			data, err := os.ReadFile(filepath.Join(home, ".ssh", name))
			if err != nil {
				continue
			}
			s, err := ssh.ParsePrivateKey(data)
			if err != nil {
				continue
			}
			signers = appendNewSigner(signers, s)
		}
	}
	if len(signers) == 0 {
		cleanup()
		return nil, func() {}, errors.New("trp: no SSH key found in ssh-agent or ~/.ssh")
	}
	return signers, cleanup, nil
}

func appendNewSigner(list []ssh.Signer, s ssh.Signer) []ssh.Signer {
	blob := s.PublicKey().Marshal()
	for _, have := range list {
		if bytes.Equal(have.PublicKey().Marshal(), blob) {
			return list
		}
	}
	return append(list, s)
}

func keyHash(key ssh.PublicKey) [32]byte { return sha256.Sum256(key.Marshal()) }
