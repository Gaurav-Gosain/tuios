package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/release"
)

type fakeSource struct {
	rel     release.Release
	bodies  map[string][]byte
	err     error
	fetched []string
}

func (f *fakeSource) Latest(_ context.Context, _ bool) (release.Release, error) {
	if f.err != nil {
		return release.Release{}, f.err
	}
	return f.rel, nil
}

func (f *fakeSource) Fetch(_ context.Context, url string) (io.ReadCloser, error) {
	f.fetched = append(f.fetched, url)
	body, ok := f.bodies[url]
	if !ok {
		return nil, &release.HTTPError{Status: 404, URL: url}
	}
	return io.NopCloser(bytes.NewReader(body)), nil
}

func buildRelease(t *testing.T, tag string, binaries map[string]string) *fakeSource {
	t.Helper()
	src := &fakeSource{
		rel:    release.Release{Tag: tag, URL: "https://example.invalid/releases/" + tag},
		bodies: map[string][]byte{},
	}
	var sums strings.Builder
	for binary, contents := range binaries {
		name, err := release.AssetName(binary, tag, runtime.GOOS, runtime.GOARCH)
		if err != nil {
			t.Skipf("no asset name for %s/%s: %v", runtime.GOOS, runtime.GOARCH, err)
		}
		archive := tarGzOne(t, release.ExecutableName(binary), contents)
		url := "https://example.invalid/" + name
		src.bodies[url] = archive
		src.rel.Assets = append(src.rel.Assets, release.Asset{Name: name, URL: url, Size: int64(len(archive))})
		sum := sha256.Sum256(archive)
		fmt.Fprintf(&sums, "%s  %s\n", hex.EncodeToString(sum[:]), name)
	}
	checksumURL := "https://example.invalid/" + release.ChecksumFile
	src.bodies[checksumURL] = []byte(sums.String())
	src.rel.Assets = append(src.rel.Assets, release.Asset{Name: release.ChecksumFile, URL: checksumURL})
	return src
}

func tarGzOne(t *testing.T, name, body string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{
		Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(body)); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func installedTree(t *testing.T, currentVersion string, withWeb bool) (dir string, facts *release.Facts) {
	t.Helper()
	dir = t.TempDir()
	tuios := filepath.Join(dir, release.ExecutableName("tuios"))
	if err := os.WriteFile(tuios, []byte("old tuios"), 0o755); err != nil {
		t.Fatal(err)
	}
	if withWeb {
		web := filepath.Join(dir, release.ExecutableName("tuios-web"))
		if err := os.WriteFile(web, []byte("old tuios-web"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir, &release.Facts{
		Path:    tuios,
		BuiltBy: "goreleaser",
		Version: currentVersion,
		GOOS:    runtime.GOOS,
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path) // #nosec G304 - the test's own temp dir
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

// TestABadChecksumInstallsNothing is the case the verification exists for. A
// mismatched archive must leave both binaries exactly as they were, and the
// message must say so, because a user who is told "checksum failed" and nothing
// else does not know whether they are now half updated.
//
// Negative control: skip the Verify call in installRelease and this fails: the
// altered archive installs.
func TestABadChecksumInstallsNothing(t *testing.T) {
	dir, facts := installedTree(t, "v0.7.0", true)
	src := buildRelease(t, "v0.8.0", map[string]string{
		"tuios":     "new tuios",
		"tuios-web": "new tuios-web",
	})
	name, err := release.AssetName("tuios", "v0.8.0", runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Skip(err)
	}
	url := "https://example.invalid/" + name
	src.bodies[url] = append(src.bodies[url], 0x00)

	var out bytes.Buffer
	err = runUpdate(updateOptions{source: src, facts: facts, out: &out})
	if err == nil {
		t.Fatal("an archive that did not match its checksum was installed")
	}
	if got := readFile(t, filepath.Join(dir, release.ExecutableName("tuios"))); got != "old tuios" {
		t.Errorf("tuios was replaced despite the mismatch: %q", got)
	}
	if got := readFile(t, filepath.Join(dir, release.ExecutableName("tuios-web"))); got != "old tuios-web" {
		t.Errorf("tuios-web was replaced despite the mismatch: %q", got)
	}
	if !strings.Contains(err.Error(), "untouched") {
		t.Errorf("the message does not say the old binary is untouched:\n%v", err)
	}
}

// TestAMissingChecksumFileIsRefused. A check that is skipped whenever it is
// inconvenient is not a check.
//
// Negative control: install without a digest when checksums.txt is absent and
// this fails.
func TestAMissingChecksumFileIsRefused(t *testing.T) {
	dir, facts := installedTree(t, "v0.7.0", false)
	src := buildRelease(t, "v0.8.0", map[string]string{"tuios": "new tuios"})
	var kept []release.Asset
	for _, a := range src.rel.Assets {
		if a.Name != release.ChecksumFile {
			kept = append(kept, a)
		}
	}
	src.rel.Assets = kept

	if err := runUpdate(updateOptions{source: src, facts: facts, out: io.Discard}); err == nil {
		t.Fatal("a release with no checksums.txt was installed anyway")
	}
	if got := readFile(t, filepath.Join(dir, release.ExecutableName("tuios"))); got != "old tuios" {
		t.Errorf("tuios was replaced: %q", got)
	}
}

// TestUpdateMovesBothBinariesTogether. tuios and tuios-web are separate
// binaries that talk to one daemon, and the daemon compares their versions and
// warns when they differ. An update that moved one and not the other would
// manufacture the exact mismatch that warning exists to catch.
//
// Negative control: drop tuios-web from the wanted list in installRelease and
// this fails on the web binary's contents.
func TestUpdateMovesBothBinariesTogether(t *testing.T) {
	dir, facts := installedTree(t, "v0.7.0", true)
	src := buildRelease(t, "v0.8.0", map[string]string{
		"tuios":     "new tuios",
		"tuios-web": "new tuios-web",
	})

	var out bytes.Buffer
	if err := runUpdate(updateOptions{source: src, facts: facts, out: &out}); err != nil {
		t.Fatalf("runUpdate: %v\n%s", err, out.String())
	}
	if got := readFile(t, filepath.Join(dir, release.ExecutableName("tuios"))); got != "new tuios" {
		t.Errorf("tuios holds %q", got)
	}
	if got := readFile(t, filepath.Join(dir, release.ExecutableName("tuios-web"))); got != "new tuios-web" {
		t.Errorf("tuios-web holds %q", got)
	}
	if !strings.Contains(out.String(), "v0.8.0") {
		t.Errorf("the report does not name the version it installed:\n%s", out.String())
	}
}

// TestCheckInstallsNothing. --check has to be safe to run from a cron job.
//
// Negative control: let --check fall through to installRelease and this fails
// on the untouched-binary check.
func TestCheckInstallsNothing(t *testing.T) {
	dir, facts := installedTree(t, "v0.7.0", true)
	src := buildRelease(t, "v0.8.0", map[string]string{
		"tuios":     "new tuios",
		"tuios-web": "new tuios-web",
	})

	var out bytes.Buffer
	if err := runUpdate(updateOptions{source: src, facts: facts, out: &out, check: true}); err != nil {
		t.Fatalf("runUpdate: %v", err)
	}
	if got := readFile(t, filepath.Join(dir, release.ExecutableName("tuios"))); got != "old tuios" {
		t.Errorf("--check replaced the binary: %q", got)
	}
	if len(src.fetched) != 0 {
		t.Errorf("--check downloaded %v", src.fetched)
	}
	if !strings.Contains(out.String(), "v0.8.0 is available") {
		t.Errorf("--check does not report the newer release:\n%s", out.String())
	}
}

// TestUpdateRefusesWhatItDoesNotOwn, naming the installer and the command that
// does update it.
//
// Negative control: drop the Replaceable check in runUpdate and every row here
// proceeds to a download.
func TestUpdateRefusesWhatItDoesNotOwn(t *testing.T) {
	cases := []struct {
		name  string
		facts release.Facts
		fix   string
	}{
		{"nix", release.Facts{Path: "/nix/store/x-tuios/bin/tuios"}, "nix profile"},
		{"homebrew", release.Facts{Path: "/opt/homebrew/Cellar/tuios/0.7.0/bin/tuios"}, "brew upgrade"},
		{"system package", release.Facts{Path: "/usr/bin/tuios", BuiltBy: "goreleaser"}, "package manager"},
		{"source build", release.Facts{Path: "/home/x/.local/bin/tuios", BuiltBy: "install.sh"}, "scripts/install.sh"},
		{"go install", release.Facts{Path: "/home/x/go/bin/tuios", ModuleVersion: "v0.7.0"}, "go install"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := buildRelease(t, "v0.8.0", map[string]string{"tuios": "new tuios"})
			facts := tc.facts
			err := runUpdate(updateOptions{source: src, facts: &facts, out: io.Discard})
			if err == nil {
				t.Fatal("the update was not refused")
			}
			if !strings.Contains(err.Error(), tc.fix) {
				t.Errorf("the refusal does not name %q:\n%v", tc.fix, err)
			}
			if len(src.fetched) != 0 {
				t.Errorf("a refused update still downloaded %v", src.fetched)
			}
		})
	}
}

// TestRefusalHappensBeforeTheNetwork, stated on its own because it is what
// makes `tuios update` safe to run on a machine with no network and a packaged
// binary: the answer is the same either way.
//
// Negative control: look up the release before calling Detect and this fails
// with the transport error instead of the refusal.
func TestRefusalHappensBeforeTheNetwork(t *testing.T) {
	src := &fakeSource{err: errors.New("dial tcp: no route to host")}
	facts := release.Facts{Path: "/nix/store/x-tuios/bin/tuios"}
	err := runUpdate(updateOptions{source: src, facts: &facts, out: io.Discard})
	if err == nil || !strings.Contains(err.Error(), "Nix") {
		t.Errorf("got %v, want the Nix refusal rather than a network error", err)
	}
}

// TestANonReleaseBuildIsNotToldItIsOutOfDate. A "dev+sha" build has no version
// to compare, and telling its owner to update would be telling them to throw
// away the build they made on purpose.
//
// Negative control: treat an unparsable version as older than everything and
// this fails: the source build downloads and installs a release over itself.
func TestANonReleaseBuildIsNotToldItIsOutOfDate(t *testing.T) {
	dir, facts := installedTree(t, "dev+abc123def456", false)
	src := buildRelease(t, "v0.8.0", map[string]string{"tuios": "new tuios"})

	err := runUpdate(updateOptions{source: src, facts: facts, out: io.Discard})
	if err == nil {
		t.Fatal("an unversioned build was updated without comment")
	}
	if got := readFile(t, filepath.Join(dir, release.ExecutableName("tuios"))); got != "old tuios" {
		t.Errorf("the binary was replaced: %q", got)
	}
	if len(src.fetched) != 0 {
		t.Errorf("an unversioned build downloaded %v", src.fetched)
	}
}

func TestUpdateReplacesResolvedFile(t *testing.T) {
	dir, facts := installedTree(t, "v0.7.0", false)
	other := facts.Path
	facts.Path = filepath.Join(dir, "tuios-stable")
	if err := os.Rename(other, facts.Path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, []byte("another program"), 0o755); err != nil {
		t.Fatal(err)
	}
	src := buildRelease(t, "v0.8.0", map[string]string{"tuios": "new"})
	if err := runUpdate(updateOptions{source: src, facts: facts, out: io.Discard}); err != nil {
		t.Fatal(err)
	}
	if readFile(t, other) != "another program" || readFile(t, facts.Path) != "new" {
		t.Fatal("update replaced the wrong executable")
	}
}

func TestUpdateSkipsWebLinkAndDirectory(t *testing.T) {
	for _, kind := range []string{"link", "directory"} {
		t.Run(kind, func(t *testing.T) {
			dir, facts := installedTree(t, "v0.7.0", false)
			path := filepath.Join(dir, release.ExecutableName("tuios-web"))
			if kind == "link" {
				if err := os.Symlink(facts.Path, path); err != nil {
					t.Skip(err)
				}
			} else if err := os.Mkdir(path, 0o700); err != nil {
				t.Fatal(err)
			}
			src := buildRelease(t, "v0.8.0", map[string]string{"tuios": "new", "tuios-web": "web"})
			var out bytes.Buffer
			if err := runUpdate(updateOptions{source: src, facts: facts, out: &out}); err != nil {
				t.Fatal(err)
			}
			if fi, err := os.Lstat(path); err != nil || fi.Mode().IsRegular() || !strings.Contains(out.String(), "Skipped") {
				t.Fatalf("web path changed or no notice: %v %s", err, out.String())
			}
		})
	}
}

func TestUpdateWriteAdvice(t *testing.T) {
	for err, want := range map[error]string{syscall.ENOSPC: "Free space", os.ErrPermission: "folder permissions"} {
		got := updateWriteError("test bin", &os.PathError{Op: "write", Path: "test bin", Err: err})
		if !errors.Is(got, err) || !strings.Contains(got.Error(), want) {
			t.Fatalf("%v: %v", err, got)
		}
	}
}

func TestUpdateBusyOnMac(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("launching two updaters on macOS")
	}
	dir, facts := installedTree(t, "v0.7.0", true)
	unlock, err := lockUpdate(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	src := buildRelease(t, "v0.8.0", map[string]string{"tuios": "new", "tuios-web": "new"})
	err = runUpdate(updateOptions{source: src, facts: facts, out: io.Discard})
	if err == nil || !strings.Contains(err.Error(), "Wait") || len(src.fetched) != 0 || readFile(t, facts.Path) != "old tuios" {
		t.Fatalf("second update: %v, downloads: %v", err, src.fetched)
	}
}

func TestUpdateRestoresFirstFileOnSecondFailure(t *testing.T) {
	dir, facts := installedTree(t, "v0.7.0", true)
	web := filepath.Join(dir, release.ExecutableName("tuios-web"))
	var staged []*release.Staged
	for _, target := range []string{facts.Path, web} {
		s, err := release.Stage(target, []byte("replacement"), 0o755)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Discard()
		staged = append(staged, s)
	}
	staged[1].Target = filepath.Join(dir, "missing", "web")
	if err := commitUpdate(staged); err == nil {
		t.Fatal("expected the second rename to fail")
	}
	if readFile(t, facts.Path) != "old tuios" || readFile(t, web) != "old tuios-web" {
		t.Fatal("the old pair changed")
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 2 {
		t.Fatalf("leftover files: %v, %v", entries, err)
	}
}

func TestUpdateDoesNotAssumeThereIsADaemon(t *testing.T) {
	var out bytes.Buffer
	reportDaemonAfterUpdate(&out)
	if strings.Contains(out.String(), "is still running") || !strings.Contains(out.String(), "daemon upgrade") {
		t.Fatal(out.String())
	}
}

func TestUpdateStartsInstalledMacBinary(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS only")
	}
	_, facts := installedTree(t, "v0.7.0", true)
	src := buildRelease(t, "v0.8.0", map[string]string{
		"tuios":     "#!/bin/sh\n[ \"$(cat \"$0-web\")\" = ready ] || exit 1\nprintf '%s' \"$*\" >>\"$0.started\"\necho 'tuios version 0.8.0'\n",
		"tuios-web": "ready",
	})
	if err := runUpdate(updateOptions{source: src, facts: facts, out: io.Discard}); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, facts.Path+".started"); got != "--version" {
		t.Fatalf("expected one version check after both replacements, got %q", got)
	}
}

func TestUpdateStopsWhenBackupFails(t *testing.T) {
	dir, facts := installedTree(t, "v0.7.0", true)
	main, err := release.Stage(facts.Path, []byte("new"), 0o755)
	if err != nil {
		t.Fatal(err)
	}
	defer main.Discard()
	web, err := release.Stage(filepath.Join(dir, "tuios-web"), []byte("new"), 0o755)
	if err != nil {
		t.Fatal(err)
	}
	defer web.Discard()
	if err := os.Rename(facts.Path, facts.Path+".old"); err != nil {
		t.Fatal(err)
	}
	web.Target = filepath.Join(dir, "missing", "web")
	if err := commitUpdate([]*release.Staged{main, web}); err == nil {
		t.Fatal("expected a backup error")
	}
	if _, err := os.Lstat(facts.Path); !os.IsNotExist(err) {
		t.Fatal("installed a new main binary without a backup")
	}
}

func TestUpdateBackupWithoutHardLinks(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, "tuios"), filepath.Join(dir, "backup")
	if err := os.WriteFile(from, []byte("old program"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := copyProgram(from, to); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(to)
	if err != nil || readFile(t, to) != "old program" || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o755 {
		t.Fatalf("the copy cannot take the place of the program: %v, %v", fi, err)
	}
}
