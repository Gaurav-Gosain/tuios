// Package pairclient is the phone's side of tuios pair: it reads the
// tuios://pair link of the QR code, sends the phone's public key to the
// computer, and checks the answer, so the phone keeps a host key it can
// trust for its SSH link.
//
// The exchange is the one cmd/tuios/pair_command.go serves: a POST of
// {device, key, mac} to /v1/pair on one of the link's pairing addresses,
// where mac is an HMAC-SHA256 with the link's token. The answer carries the
// ssh user, the forced command, the host key and a MAC over them with the
// same token, so a machine that did not show the code cannot answer.
package pairclient

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Gaurav-Gosain/tuios/internal/dial"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

// Protocol names the exchange in its MACs.
const Protocol = "tuios-pair-v1"

// Path is where the computer takes the request.
const Path = "/v1/pair"

// Link is what a tuios://pair code holds.
type Link struct {
	// Machine is the computer's name, for the screen.
	Machine string
	// User is the account on the computer.
	User string
	// SSH are the computer's ssh addresses, as host:port.
	SSH []string
	// PairAddrs are the addresses that take the pairing request.
	PairAddrs []string
	// Fingerprint is the SHA256 fingerprint of the computer's host key.
	Fingerprint string
	// Tailnet is the tailnet inside the app, or nil.
	Tailnet dial.Tailnet
	token   []byte
}

// ErrVersion says that a link is from a tuios that pairs in a newer way.
var ErrVersion = errors.New("this pairing code is from a newer tuios. Update the app")

// IsLink reports whether s looks like a pairing link.
func IsLink(s string) bool { return strings.HasPrefix(strings.TrimSpace(s), "tuios://pair") }

// Parse reads a tuios://pair link.
func Parse(raw string) (Link, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "tuios" || u.Host != "pair" {
		return Link{}, errors.New("this is not a tuios pairing code")
	}
	q := u.Query()
	if v := q.Get("v"); v != "1" {
		return Link{}, errfmt.Errorf("version %q: %w", v, ErrVersion)
	}
	l := Link{Machine: q.Get("m"), User: q.Get("u"), Fingerprint: q.Get("fp"), SSH: split(q.Get("s")), PairAddrs: split(q.Get("p"))}
	l.token, err = base64.RawURLEncoding.DecodeString(q.Get("t"))
	switch {
	case err != nil || len(l.token) < 16:
		return Link{}, errors.New("the pairing code has no valid token")
	case len(l.PairAddrs) == 0:
		return Link{}, errors.New("the pairing code has no address to pair with")
	case len(l.SSH) == 0:
		return Link{}, errors.New("the pairing code has no ssh address")
	case !strings.HasPrefix(l.Fingerprint, "SHA256:"):
		return Link{}, errors.New("the pairing code has no host key fingerprint")
	}
	return l, nil
}

func split(s string) []string {
	var out []string
	for p := range strings.SplitSeq(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// MAC is the HMAC the exchange uses, base64url without padding.
func MAC(token []byte, msg string) string {
	m := hmac.New(sha256.New, token)
	m.Write([]byte(msg))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// Check is the six digit code that both screens show for key, so the
// person can compare them.
func (l Link) Check(key string) string {
	m := hmac.New(sha256.New, l.token)
	m.Write([]byte(Protocol + "-check\n" + key))
	return fmt.Sprintf("%06d", binary.BigEndian.Uint32(m.Sum(nil)[:4])%1000000)
}

// Result is what the computer answered to a pairing that worked.
type Result struct {
	// Device is the name the computer gave the phone.
	Device string
	// User and Command are the ssh account and the forced command.
	User, Command string
	// HostKey is the computer's host key, as one authorized_keys line.
	HostKey string
	// SSH are the computer's ssh addresses, from the link.
	SSH []string
	// Check is the six digit check code.
	Check string
	// Waits is true when the computer holds back a part of what this device
	// may do, until tuios config apply runs there.
	Waits bool
}

// Error is a refusal the computer sent, in words for the person.
type Error struct {
	Status int
	Text   string
}

func (e *Error) Error() string { return e.Text }

// Pair sends key (one authorized_keys line) as device to the first pairing
// address that answers, and checks the answer. It looks for an address that
// connects on all of them at once, so one that is dead costs no wait. The person at the computer
// accepts the key there, so a call can take as long as they take.
func (l Link) Pair(ctx context.Context, device, key string) (Result, error) {
	key = strings.TrimSpace(key)
	body, _ := jsonx.Marshal(map[string]string{
		"device": device,
		"key":    key,
		"mac":    MAC(l.token, Protocol+"\n"+device+"\n"+key),
	})
	addrs, err := l.reach(ctx)
	if err != nil {
		return Result{}, errfmt.Errorf("could not reach the computer to pair. Check that the phone is on the same network or tailnet. %w", err)
	}
	var errs []error
	for _, addr := range addrs {
		res, err := l.post(ctx, addr, body)
		if err == nil {
			res.SSH = l.SSH
			return res, nil
		}
		if _, ok := errors.AsType[*Error](err); ok {
			return Result{}, err
		}
		errs = append(errs, errfmt.Errorf("%s: %w", addr, err))
	}
	return Result{}, errfmt.Errorf("could not reach the computer to pair. Check that the phone is on the same network or tailnet. %w", errors.Join(errs...))
}

func (l Link) reach(ctx context.Context) ([]string, error) {
	d := net.Dialer{Timeout: dialTimeout}
	c, first, err := dial.Race(ctx, dial.Ways(l.PairAddrs, l.Tailnet), dial.Stagger, func(ctx context.Context, way string) (net.Conn, error) {
		return dial.Connect(ctx, d, l.Tailnet, way)
	}, func(c net.Conn) { _ = c.Close() })
	if err != nil {
		return nil, err
	}
	_ = c.Close()
	return dial.First(first, dial.Ways(l.PairAddrs, l.Tailnet)), nil
}

const dialTimeout = 5 * time.Second

func (l Link) post(ctx context.Context, way string, body []byte) (Result, error) {
	addr, _ := dial.Inside(way)
	connect := func(ctx context.Context, _, _ string) (net.Conn, error) {
		return dial.Connect(ctx, net.Dialer{Timeout: dialTimeout}, l.Tailnet, way)
	}
	if _, _, err := net.SplitHostPort(addr); err != nil {
		return Result{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+addr+Path, bytes.NewReader(body))
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	c := &http.Client{Timeout: 5 * time.Minute, Transport: &http.Transport{Proxy: nil, DialContext: connect}}
	resp, err := c.Do(req)
	if err != nil {
		return Result{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return Result{}, err
	}
	var r struct {
		OK      bool   `json:"ok"`
		Error   string `json:"error"`
		Device  string `json:"device"`
		User    string `json:"user"`
		Command string `json:"command"`
		HostKey string `json:"host_key"`
		MAC     string `json:"mac"`
		Check   string `json:"check"`
		Waits   bool   `json:"waits"`
	}
	if err := jsonx.Unmarshal(raw, &r); err != nil {
		return Result{}, errfmt.Errorf("the answer is not JSON (HTTP %d)", resp.StatusCode)
	}
	if !r.OK {
		msg := r.Error
		if msg == "" {
			msg = fmt.Sprintf("The computer refused the request (HTTP %d).", resp.StatusCode)
		}
		return Result{}, &Error{Status: resp.StatusCode, Text: msg}
	}
	want := MAC(l.token, Protocol+"-ok\n"+r.Device+"\n"+r.HostKey)
	if !hmac.Equal([]byte(want), []byte(r.MAC)) {
		return Result{}, &Error{Status: resp.StatusCode, Text: "The answer does not match the code. Another machine may have answered. Do not use this pairing."}
	}
	pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(r.HostKey))
	if err != nil {
		return Result{}, &Error{Status: resp.StatusCode, Text: "The computer sent a host key that is not valid."}
	}
	if fp := ssh.FingerprintSHA256(pub); fp != l.Fingerprint {
		return Result{}, &Error{Status: resp.StatusCode, Text: "The host key does not match the code. Do not use this pairing."}
	}
	return Result{Device: r.Device, User: r.User, Command: r.Command, HostKey: strings.TrimSpace(r.HostKey), Check: r.Check, Waits: r.Waits}, nil
}
