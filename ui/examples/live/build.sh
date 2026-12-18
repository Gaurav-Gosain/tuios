#!/bin/sh
# build.sh: build the static site of the live gallery into public/.
# app.wasm is the gallery and play.wasm the playground, for js/wasm. The
# loom_nomermaid tag leaves the diagram drawing out of both. Each page runs
# its file with wasm_exec.js and live.js. The web terminal client of sip goes into public/static/. gen
# writes the gallery page, the playground page and the curl tour. Then
# deploy with wrangler deploy, or run it locally with wrangler dev.
#
# COMPILER=marmot (the default) builds the wasm files with marmot.
# COMPILER=go builds them with the go command.
set -eu
cd "$(dirname "$0")"
SIP=github.com/Gaurav-Gosain/sip@v0.10.1-0.20261218185645-ff63499ee535
MARMOT=${MARMOT:-marmot}
COMPILER=${COMPILER:-marmot}
dir=$(GOWORK=off GOFLAGS=-mod=mod go mod download -json "$SIP" | sed -n 's/.*"Dir": "\(.*\)",/\1/p')
[ -d "$dir/static" ] || { echo "build.sh: cannot find the static files of $SIP" >&2; exit 1; }
rm -rf public
mkdir -p public
cp -R "$dir/static" public/static
chmod -R u+w public
rm -f public/static/index.html
case $COMPILER in
marmot)
	GOWORK=off "$MARMOT" build -target js/wasm -release -tags loom_nomermaid -o public/app.wasm ./browser
	GOWORK=off "$MARMOT" build -target js/wasm -release -tags loom_nomermaid -o public/play.wasm ./playwasm
	cp "$(GOWORK=off "$MARMOT" env MARMOT_WASM_EXEC)" public/wasm_exec.js
	;;
go)
	GOWORK=off GOOS=js GOARCH=wasm go build -trimpath -tags loom_nomermaid -ldflags='-s -w' -o public/app.wasm ./browser
	GOWORK=off GOOS=js GOARCH=wasm go build -trimpath -tags loom_nomermaid -ldflags='-s -w' -o public/play.wasm ./playwasm
	cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" public/wasm_exec.js
	;;
*)
	echo "build.sh: COMPILER is marmot or go, not $COMPILER" >&2
	exit 1
	;;
esac
cp live.js public/live.js
GOWORK=off go run ./gen -o public -examples ../../../tml/testdata/examples,../../cli/examples
printf '/static/*\n  Cache-Control: public, max-age=86400\n/app.wasm\n  Cache-Control: public, max-age=300\n/play.wasm\n  Cache-Control: public, max-age=300\n/play\n  Content-Security-Policy: frame-ancestors %s\n  X-Frame-Options: SAMEORIGIN\n' "'self'" > public/_headers
