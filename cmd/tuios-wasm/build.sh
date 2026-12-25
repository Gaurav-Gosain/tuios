#!/bin/sh
# Builds tuios for the browser and writes everything the docs site's /learn
# page needs into one directory. See README.md for the list.
#
# Usage: cmd/tuios-wasm/build.sh [--raw] [outdir]
#
#   --raw   keep the uncompressed tuios.wasm as well (it is over Cloudflare's
#           25 MiB per-file limit, so the site never ships it)
#
# Needs go, gzip and brotli. The fonts are sip's WOFF2 files. The build fails
# if sip does not ship them.
set -e
raw=0
if [ "$1" = "--raw" ]; then
	raw=1
	shift
fi
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
out=${1:-"$root/.wasm-build/site"}
export GOWORK=off
modfile=$("$here/prepare.sh")
mkdir -p "$out/fonts"
out=$(cd "$out" && pwd)
cd "$root"

GOOS=js GOARCH=wasm go build -modfile "$modfile" -trimpath -ldflags "-s -w" \
	-o "$out/tuios.wasm" ./cmd/tuios-wasm
# brotli takes two minutes on one core, so both run beside the steps below.
gzip -9 -n -c "$out/tuios.wasm" >"$out/tuios.wasm.gz" &
gzip_pid=$!
brotli -q 11 -f -o "$out/tuios.wasm.br" "$out/tuios.wasm" &
brotli_pid=$!
trap 'kill "$gzip_pid" "$brotli_pid" 2>/dev/null || true' EXIT

cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" "$out/"

# The renderer is sip's webterm bundle (xterm.js with the WebGL addon), from
# the sip version go.mod already pins. The js build does not import sip, so
# nothing has downloaded it yet on a cold module cache, and go list -m would
# print an empty directory. Download it first.
go mod download -modfile "$modfile" github.com/Gaurav-Gosain/sip
sip=$(go list -modfile "$modfile" -m -f '{{.Dir}}' github.com/Gaurav-Gosain/sip)
if [ -z "$sip" ] || [ ! -f "$sip/static/webterm.js" ]; then
	echo "build.sh: sip's webterm bundle not found (sip dir: '$sip')" >&2
	exit 1
fi
cp "$sip/static/webterm.js" "$sip/static/webterm.css" "$sip/static/xterm.css" "$out/"
# A newer sip ships the vtgl renderer as its own file, and the page loads it
# only for ?renderer=vtgl. sip v0.8.5 and older carry vtgl inside webterm.js.
if [ -f "$sip/static/webterm-vtgl.js" ]; then
	cp "$sip/static/webterm-vtgl.js" "$out/"
fi

# The fonts are cut down to the characters tuios and the lessons can draw
# (cmd/tuios-wasm/glyphs), about a quarter of their size. Without pyftsubset
# (fonttools, with brotli for WOFF2) they ship whole.
glyphs=""
if command -v pyftsubset >/dev/null 2>&1; then
	glyphs=$(mktemp)
	GOOS=js GOARCH=wasm go list -modfile "$modfile" -deps \
		-f '{{if not .Standard}}{{.Dir}}{{range .GoFiles}} {{.}}{{end}}{{range .EmbedFiles}} {{.}}{{end}}{{end}}' \
		./cmd/tuios-wasm | go run -modfile "$modfile" ./cmd/tuios-wasm/glyphs >"$glyphs"
else
	echo "build.sh: pyftsubset not found, so the fonts ship whole. Install fonttools and brotli to cut them." >&2
fi
for face in Regular Bold; do
	woff2="$sip/static/fonts/JetBrainsMonoNerdFontMono-$face.woff2"
	if [ ! -f "$woff2" ]; then
		echo "build.sh: sip has no $woff2. Pin sip v0.9.0 or newer." >&2
		exit 1
	fi
	if [ -n "$glyphs" ]; then
		pyftsubset "$woff2" --unicodes-file="$glyphs" --flavor=woff2 \
			--output-file="$out/fonts/JetBrainsMonoNerdFontMono-$face.woff2" 2>/dev/null
	else
		cp "$woff2" "$out/fonts/"
	fi
done
[ -z "$glyphs" ] || rm -f "$glyphs"

# The lessons, the same bytes tuios.lessons() returns. The docs site's hub
# reads them without loading the wasm, and checks the hash in manifest.json
# against the engine it loads. It reads the same go.mod copy as the wasm
# build: GOWORK is off, so the plain go.mod would fetch each library at its
# pin, and a pinned commit that is only on a fork cannot be fetched.
go run -modfile "$modfile" ./cmd/tuios-wasm/lessonsjson >"$out/lessons.json"

if [ -d "$here/web" ]; then
	cp -R "$here/web/." "$out/"
fi
wait "$gzip_pid"
wait "$brotli_pid"
trap - EXIT
chmod -R u+w "$out"

# manifest.json: what was built, from which commit, and how big.
sha() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum "$1" | cut -d' ' -f1
	else
		shasum -a 256 "$1" | cut -d' ' -f1
	fi
}
size() { wc -c <"$1" | tr -d ' '; }
commit=$(git rev-parse HEAD 2>/dev/null || echo unknown)
version=$(git describe --tags --always 2>/dev/null || echo dev)
rawsize=$(size "$out/tuios.wasm")
if [ "$raw" = 0 ]; then
	rm -f "$out/tuios.wasm"
fi
{
	printf '{\n  "version": "%s",\n  "commit": "%s",\n' "$version" "$commit"
	printf '  "lessons": "%s",\n' "$(sha "$out/lessons.json")"
	printf '  "wasm": {"raw": %s, "gzip": %s, "brotli": %s},\n' \
		"$rawsize" "$(size "$out/tuios.wasm.gz")" "$(size "$out/tuios.wasm.br")"
	printf '  "files": {\n'
	first=1
	for f in $(cd "$out" && find . -type f ! -name manifest.json | sed 's|^\./||' | sort); do
		[ "$first" = 1 ] || printf ',\n'
		first=0
		printf '    "%s": {"size": %s, "sha256": "%s"}' "$f" "$(size "$out/$f")" "$(sha "$out/$f")"
	done
	printf '\n  }\n}\n'
} >"$out/manifest.json"

echo "tuios.wasm: raw $rawsize, gzip $(size "$out/tuios.wasm.gz"), brotli $(size "$out/tuios.wasm.br") bytes"
echo "wrote $out"
