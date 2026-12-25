package tuie2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

const backendEnv = "TUIOS_E2E_BACKEND"

var simOn bool

func setupBackend() error {
	switch v := os.Getenv(backendEnv); v {
	case "", "real":
		return nil
	case "sim":
		simOn = true
	default:
		return fmt.Errorf("%s=%q: use real or sim", backendEnv, v)
	}
	return setupSim()
}

const simBinEnv = "TUIOS_E2E_SIM_BIN"

func runAsTuiosIfAsked() {
	bin := os.Getenv(simBinEnv)
	if bin == "" || len(os.Args) < 2 || strings.HasPrefix(os.Args[1], "-test.") {
		return
	}
	err := syscall.Exec(bin, os.Args, os.Environ())
	fmt.Fprintf(os.Stderr, "e2e: run %s: %v\n", bin, err)
	os.Exit(2)
}

func goEnv(key string) (string, error) {
	out, err := exec.Command("go", "env", key).Output()
	return strings.TrimSpace(string(out)), err
}

func requireReal(t *testing.T, why string) {
	t.Helper()
	if simOn {
		t.Skipf("needs the real backend: %s", why)
	}
}

var simFarRoots sync.Map

func simFarRoot(base string) {
	if simOn {
		simFarRoots.Store(base, true)
	}
}

func simFar(base string) bool {
	_, ok := simFarRoots.Load(base)
	return ok
}

func simBeforeCLI(t *testing.T, base string, args []string) (out string, done bool) {
	t.Helper()
	return simBeforeCLIEnv(t, base, nil, args)
}

func tail(b []byte, n int) []byte {
	if len(b) > n {
		return b[len(b)-n:]
	}
	return b
}

var traceFile = os.Getenv("TUITEST_TRACE")

var traceMu sync.Mutex

func traceLine(t *testing.T, stream, what string) {
	traceMu.Lock()
	defer traceMu.Unlock()
	f, err := os.OpenFile(traceFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	what = strings.NewReplacer("\t", " ", "\n", " ").Replace(what)
	_, _ = fmt.Fprintf(f, "%s\t%s\t%s\n", t.Name(), stream, what)
}

func traceCLI(t *testing.T, args []string) {
	if traceFile != "" {
		traceLine(t, "cli", strings.Join(args, " "))
	}
}

var clientCount sync.Map

func traceOptions(t *testing.T) []tuitest.Option {
	if traceFile == "" {
		return nil
	}
	return []tuitest.Option{tuitest.WithCastDir(filepath.Join(t.TempDir(), "casts"))}
}

func traceClient(t *testing.T, term *tuitest.Terminal) {
	if traceFile == "" {
		return
	}
	v, _ := clientCount.LoadOrStore(t, new(int))
	n := v.(*int)
	*n++
	stream := fmt.Sprintf("client%d", *n)
	t.Cleanup(func() {
		var b bytes.Buffer
		if err := term.WriteCast(&b); err != nil {
			return
		}
		for i, line := range bytes.Split(b.Bytes(), []byte("\n")) {
			if i == 0 || len(line) == 0 {
				continue
			}
			var ev []any
			if json.Unmarshal(line, &ev) != nil || len(ev) != 3 || ev[1] != "m" {
				continue
			}
			label, _ := ev[2].(string)
			traceLine(t, stream, label)
		}
	})
}
