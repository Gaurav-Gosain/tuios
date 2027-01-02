package release

import "testing"

// Detect decides whether a binary is ours to overwrite, and getting it wrong in
// the permissive direction corrupts a package manager's view of the world
// silently. Every row here is a real install path taken from the project's own
// packaging.
func TestDetect(t *testing.T) {
	cases := []struct {
		name        string
		facts       Facts
		want        Origin
		replaceable bool
	}{
		{
			name:        "curl script into /usr/local/bin",
			facts:       Facts{Path: "/usr/local/bin/tuios", BuiltBy: "goreleaser", Version: "v0.7.0"},
			want:        OriginRelease,
			replaceable: true,
		},
		{
			name:        "curl script into a home directory",
			facts:       Facts{Path: "/home/x/.local/bin/tuios", BuiltBy: "goreleaser", Version: "v0.7.0"},
			want:        OriginRelease,
			replaceable: true,
		},
		{
			name:  "AUR package in /usr/bin",
			facts: Facts{Path: "/usr/bin/tuios", BuiltBy: "goreleaser", Version: "v0.7.0"},
			want:  OriginSystemPackage,
		},
		{
			name:  "FreeBSD package in /usr/local/bin",
			facts: Facts{Path: "/usr/local/bin/tuios", BuiltBy: "freebsd", Version: "0.14.0", GOOS: "freebsd"},
			want:  OriginSystemPackage,
		},
		{
			name:        "curl script into /usr/local/bin on FreeBSD",
			facts:       Facts{Path: "/usr/local/bin/tuios", BuiltBy: "goreleaser", Version: "v0.14.0", GOOS: "freebsd"},
			want:        OriginRelease,
			replaceable: true,
		},
		{
			name:  "nix store",
			facts: Facts{Path: "/nix/store/abc123-tuios-0.7.0/bin/tuios", BuiltBy: "unknown", Version: "v0.7.0"},
			want:  OriginNixStore,
		},
		{
			name:  "homebrew cellar on apple silicon",
			facts: Facts{Path: "/opt/homebrew/Cellar/tuios/0.7.0/bin/tuios", BuiltBy: "goreleaser", GOOS: "darwin"},
			want:  OriginHomebrew,
		},
		{
			name:  "homebrew cask",
			facts: Facts{Path: "/opt/homebrew/Caskroom/tuios/0.7.0/tuios", BuiltBy: "goreleaser", GOOS: "darwin"},
			want:  OriginHomebrew,
		},
		{
			name: "homebrew prefix on intel",
			facts: Facts{
				Path: "/usr/local/bin/tuios", BuiltBy: "goreleaser",
				GOOS: "darwin", BrewPrefix: "/usr/local",
			},
			want: OriginHomebrew,
		},
		{
			name:  "linuxbrew",
			facts: Facts{Path: "/home/linuxbrew/.linuxbrew/bin/tuios", BuiltBy: "goreleaser"},
			want:  OriginHomebrew,
		},
		{
			name:  "built from source by scripts/install.sh",
			facts: Facts{Path: "/home/x/.local/bin/tuios", BuiltBy: "install.sh", Version: "dev+abc123def456"},
			want:  OriginSourceScript,
		},
		{
			name: "go install",
			facts: Facts{
				Path: "/home/x/go/bin/tuios", BuiltBy: "unknown",
				Version: "dev", ModuleVersion: "v0.7.0",
			},
			want: OriginGoInstall,
		},
		{
			name: "local go build",
			facts: Facts{
				Path: "/home/x/tuios/tuios", BuiltBy: "unknown",
				Version: "dev", ModuleVersion: "(devel)",
			},
			want: OriginUnknown,
		},
		{
			name:  "distroless container",
			facts: Facts{Path: "/tuios", BuiltBy: "unknown", Version: "dev"},
			want:  OriginUnknown,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Detect(tc.facts)
			if got.Origin != tc.want {
				t.Errorf("Origin = %v, want %v", got.Origin, tc.want)
			}
			if got.Replaceable != tc.replaceable {
				t.Errorf("Replaceable = %v, want %v", got.Replaceable, tc.replaceable)
			}
		})
	}
}

// TestOnlyAReleaseBuildIsReplaceable, stated as its own claim so a new Origin
// added later cannot become replaceable by accident.
//
// Negative control: set Replaceable on any other branch and this fails.
func TestOnlyAReleaseBuildIsReplaceable(t *testing.T) {
	for _, f := range []Facts{
		{Path: "/usr/local/bin/tuios", BuiltBy: "goreleaser"},
		{Path: "/usr/local/bin/tuios", BuiltBy: "freebsd"},
		{Path: "/usr/bin/tuios", BuiltBy: "goreleaser"},
		{Path: "/nix/store/x/bin/tuios", BuiltBy: "goreleaser"},
		{Path: "/home/x/.local/bin/tuios", BuiltBy: "install.sh"},
		{Path: "/tmp/tuios", BuiltBy: "unknown"},
	} {
		p := Detect(f)
		if p.Replaceable != (p.Origin == OriginRelease) {
			t.Errorf("%s: Origin=%v but Replaceable=%v", f.Path, p.Origin, p.Replaceable)
		}
	}
}

// TestFreeBSDPackageFixNamesPkg. The system package rule for /usr/bin names an
// AUR helper, which does not exist on FreeBSD.
func TestFreeBSDPackageFixNamesPkg(t *testing.T) {
	p := Detect(Facts{Path: "/usr/local/bin/tuios", BuiltBy: "freebsd", GOOS: "freebsd"})
	if want := "pkg upgrade tuios"; p.Fix != want {
		t.Errorf("Fix = %q, want %q", p.Fix, want)
	}
}

// TestHomebrewFixNamesFormulaOrCask. `brew install tuios` is the homebrew-core
// formula, which lives in the Cellar; the tap ships a cask, which lives in the
// Caskroom. `brew upgrade --cask tuios` on a formula install fails, so the
// command printed has to follow the path.
//
// Negative control: return "brew upgrade --cask tuios" for every Homebrew path
// and the two Cellar rows and the tuios-ghostty row fail.
func TestHomebrewFixNamesFormulaOrCask(t *testing.T) {
	cases := []struct {
		path string
		want string
	}{
		{"/opt/homebrew/Cellar/tuios/0.8.0/bin/tuios", "brew upgrade tuios"},
		{"/home/linuxbrew/.linuxbrew/Cellar/tuios/0.8.0/bin/tuios", "brew upgrade tuios"},
		{"/opt/homebrew/Caskroom/tuios/0.8.0/tuios", "brew upgrade --cask tuios"},
		{"/home/linuxbrew/.linuxbrew/Caskroom/tuios-ghostty/0.9.0/tuios", "brew upgrade --cask tuios-ghostty"},
	}
	for _, tc := range cases {
		p := Detect(Facts{Path: tc.path, BuiltBy: "goreleaser", GOOS: "darwin"})
		if p.Origin != OriginHomebrew {
			t.Fatalf("%s: Origin = %v, want Homebrew", tc.path, p.Origin)
		}
		if p.Fix != tc.want {
			t.Errorf("%s: Fix = %q, want %q", tc.path, p.Fix, tc.want)
		}
	}
}
