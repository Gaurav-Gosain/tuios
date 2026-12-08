package session

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// Principal is a client that proved an SSH key.
type Principal struct {
	Key ssh.PublicKey
	// Fingerprint is the SHA256 fingerprint ssh-keygen prints for Key.
	Fingerprint string
	// Comment is the comment of the matching authorized_keys line.
	Comment string
	// Command is the command= option of the matching line, or "" when the
	// line has none. A server gives such a key no more than that command
	// gives it over SSH. AuthorizedKeys.Command decides which commands a
	// server can serve.
	Command string
	// NoPTY is true when the line has no-pty, or restrict with no pty after
	// it. The server then gives the key no terminal.
	NoPTY bool
	// NoPortForwarding is true when the line has no-port-forwarding, or
	// restrict with no port-forwarding after it. The server then opens no
	// forward for the key.
	NoPortForwarding bool
}

// Authorizer decides whether a proven key may use the server.
type Authorizer interface {
	Authorize(key ssh.PublicKey, remote net.Addr) (Principal, error)
}

// ErrNotAuthorized reports a key the server does not accept.
var ErrNotAuthorized = errors.New("trp: this key is not in authorized_keys")

// AuthorizedKeys is an Authorizer backed by an OpenSSH authorized_keys file.
// It reads the file again when its size or time changes.
//
// It applies the options of a line as sshd does, or refuses the line. from=
// and expiry-time= are checked on each Authorize. restrict and no-pty set
// Principal.NoPTY. restrict and no-port-forwarding set
// Principal.NoPortForwarding. The flags for agent and X11 forwarding have no
// effect, because TRP forwards neither. A line with command= authorizes its key only
// when Command accepts the command. Any other option refuses the line, with a
// KeyOptionError that names it.
type AuthorizedKeys struct {
	Path string
	// Command, when set, decides whether the server can serve a line with
	// command=. It returns nil to accept the command, else a reason for the
	// person. When Command is nil, every line with command= is refused.
	Command func(command string) error

	now func() time.Time

	mu    sync.Mutex
	stamp string
	keys  []authorizedKey
}

type authorizedKey struct {
	blob    []byte
	comment string
	limits  keyLimits
}

const maxAuthorizedKeys = 1 << 20

func parseAuthorizedKeys(data []byte) []authorizedKey {
	var out []authorizedKey
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 4096), 64<<10)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 || line[0] == '#' {
			continue
		}
		pub, comment, opts, _, err := ssh.ParseAuthorizedKey(line)
		if err != nil {
			continue
		}
		if _, isCert := pub.(*ssh.Certificate); isCert {
			continue
		}
		out = append(out, authorizedKey{blob: pub.Marshal(), comment: comment, limits: parseKeyOptions(opts)})
	}
	return out
}

func (a *AuthorizedKeys) load() ([]authorizedKey, error) {
	st, err := os.Stat(a.Path)
	if err != nil {
		return nil, err
	}
	stamp := st.ModTime().String() + "/" + strconv.FormatInt(st.Size(), 10)
	a.mu.Lock()
	defer a.mu.Unlock()
	if stamp == a.stamp {
		return a.keys, nil
	}
	if st.Size() > maxAuthorizedKeys {
		return nil, errors.New("trp: authorized_keys is too large")
	}
	data, err := os.ReadFile(a.Path)
	if err != nil {
		return nil, err
	}
	a.keys, a.stamp = parseAuthorizedKeys(data), stamp
	return a.keys, nil
}

// Authorize accepts key when a line of the file holds it and the options of
// that line let it in from remote. Like sshd, it takes the first such line.
// When lines hold the key but none lets it in, the error is a
// KeyOptionError for the first of them.
func (a *AuthorizedKeys) Authorize(key ssh.PublicKey, remote net.Addr) (Principal, error) {
	keys, err := a.load()
	if err != nil {
		return Principal{}, ErrNotAuthorized
	}
	now := time.Now()
	if a.now != nil {
		now = a.now()
	}
	blob := key.Marshal()
	var first *KeyOptionError
	for _, k := range keys {
		if subtle.ConstantTimeCompare(k.blob, blob) != 1 {
			continue
		}
		why := k.limits.check(remote, now)
		if why == nil && k.limits.command != "" {
			if a.Command == nil {
				why = &KeyOptionError{Option: "command", Reason: noCommandHook}
			} else if err := a.Command(k.limits.command); err != nil {
				why = &KeyOptionError{Option: "command", Reason: err.Error()}
			}
		}
		if why != nil {
			if first == nil {
				first = why
			}
			continue
		}
		return Principal{Key: key, Fingerprint: ssh.FingerprintSHA256(key), Comment: k.comment, Command: k.limits.command, NoPTY: k.limits.noPTY, NoPortForwarding: k.limits.noFwd}, nil
	}
	if first != nil {
		return Principal{}, first
	}
	return Principal{}, ErrNotAuthorized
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
