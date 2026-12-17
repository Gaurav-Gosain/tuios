#!/bin/sh
# build.sh: build the live gallery Worker into dist/ with marmot, and copy
# the web terminal client of sip into public/static/. Then deploy with
# wrangler deploy, or run it locally with wrangler dev.
set -eu
cd "$(dirname "$0")"
SIP=github.com/Gaurav-Gosain/sip@v0.10.1
MARMOT=${MARMOT:-marmot}
rm -rf tour/*-*x*
GOWORK=off go run ./gentour -o tour
GOWORK=off "$MARMOT" build -target workers -release -o dist .
dir=$(GOWORK=off GOFLAGS=-mod=mod go mod download -json "$SIP" | sed -n 's/.*"Dir": "\(.*\)",/\1/p')
[ -d "$dir/static" ] || { echo "build.sh: cannot find the static files of $SIP" >&2; exit 1; }
rm -rf public
mkdir -p public
cp -R "$dir/static" public/static
chmod -R u+w public
rm -f public/static/index.html
printf '/static/*\n  Cache-Control: public, max-age=86400\n' > public/_headers
