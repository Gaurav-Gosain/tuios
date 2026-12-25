package tuie2e

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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

// variantsEnv names a folder where the lanes of one runner share the tuios
// builds that a test needs beside the one under test, such as a build with
// another version. Each is built once, by the first lane that asks, and the
// others wait for it. The folder must be new for each source tree: a build in
// it is never made again. Without it each process builds its own.
const variantsEnv = "TUIOS_E2E_VARIANTS"

var variantBuilds, variantVersions sync.Map

// stampedVariant is the path of a tuios whose version is v.
func stampedVariant(v string) (string, error) {
	bin, err := buildVariant("version "+v, "-ldflags", "-X main.version="+v)
	if err == nil {
		variantVersions.Store(bin, v)
	}
	return bin, err
}

// buildVariant is the path of a tuios built with the flags, resolved through
// symlinks. The key says what makes the build differ, and two builds that
// differ have two keys. A test must not write to the file: other tests run it.
// Its mode is 0755 whatever the umask, because a daemon refuses to run a file
// that its group can write.
func buildVariant(key string, flags ...string) (string, error) {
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
		return buildOnce(dir, flags...)
	}))
	return once.(func() (string, error))()
}

func buildOnce(dir string, flags ...string) (string, error) {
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
	build := goBuild(append(flags, "-o", bin+".new", "./cmd/tuios")...)
	build.Dir = "../.."
	if out, err := build.CombinedOutput(); err != nil {
		return "", fmt.Errorf("go build %s: %w\n%s", strings.Join(flags, " "), err, out)
	}
	if err := os.Chmod(bin+".new", 0o755); err != nil {
		return "", err
	}
	if err := os.Rename(bin+".new", bin); err != nil {
		return "", err
	}
	return bin, nil
}
