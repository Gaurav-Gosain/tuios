package tuie2e

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
)

var shippedGoFlags = sync.OnceValues(func() (string, error) {
	out, err := exec.Command("sh", "../../scripts/goflags.sh").Output()
	return strings.TrimSpace(string(out)), err
})

func goBuild(args ...string) *exec.Cmd {
	flags, err := shippedGoFlags()
	if err != nil {
		return exec.Command("sh", "-c", `echo "scripts/goflags.sh: $1" >&2; exit 1`, "sh", err.Error())
	}
	cmd := exec.Command("go", append([]string{"build"}, args...)...)
	cmd.Env = append(os.Environ(), "GOFLAGS="+flags)
	return cmd
}

const variantsEnv = "TUIOS_E2E_VARIANTS"

var variantBuilds, variantVersions sync.Map

func stampedVariant(v string) (string, error) {
	bin, err := makeVariant("version "+v, func(out string) error {
		if runtime.GOOS != "linux" {
			return buildTuios(out, "-ldflags", "-X main.version="+v)
		}
		slot, err := buildVariant("version slot", "-ldflags", "-X main.version="+versionSlot)
		if err != nil {
			return err
		}
		return stampVersion(slot, out, v)
	})
	if err == nil {
		variantVersions.Store(bin, v)
	}
	return bin, err
}

func buildVariant(key string, flags ...string) (string, error) {
	return makeVariant(key, func(out string) error { return buildTuios(out, flags...) })
}

func buildTuios(out string, flags ...string) error {
	build := goBuild(append(flags, "-o", out, "./cmd/tuios")...)
	build.Dir = "../.."
	if text, err := build.CombinedOutput(); err != nil {
		return fmt.Errorf("go build %s: %w\n%s", strings.Join(flags, " "), err, text)
	}
	return nil
}

func makeVariant(key string, write func(out string) error) (string, error) {
	once, _ := variantBuilds.LoadOrStore(key, sync.OnceValues(func() (string, error) {
		sum := sha256.Sum256([]byte(key))
		name := "tuios-e2e-variant-" + hex.EncodeToString(sum[:6])
		dir := os.Getenv(variantsEnv)
		if dir == "" {
			var err error
			if dir, err = runScratchDir(name); err != nil {
				return "", err
			}
		} else {
			dir = filepath.Join(dir, name)
		}
		return makeOnce(dir, write)
	}))
	return once.(func() (string, error))()
}

func sharedVariant(bin string) bool {
	dir := os.Getenv(variantsEnv)
	if dir == "" {
		return false
	}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	return strings.HasPrefix(bin, dir+string(filepath.Separator))
}

func makeOnce(dir string, write func(out string) error) (string, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		return "", err
	}
	lock, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return "", err
	}
	defer func() { _ = lock.Close() }()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return "", fmt.Errorf("lock %s: %w", lock.Name(), err)
	}
	bin := filepath.Join(dir, "tuios")
	if _, err := os.Stat(bin); err == nil {
		return bin, nil
	}
	if err := write(bin + ".new"); err != nil {
		return "", err
	}
	if err := os.Chmod(bin+".new", 0o755); err != nil {
		return "", err
	}
	if err := os.Rename(bin+".new", bin); err != nil {
		return "", err
	}
	return bin, nil
}
