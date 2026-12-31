#!/usr/bin/env bash
# Partition exactly the packages that link vt, including external tests.
set -euo pipefail
export PKG_CONFIG_PATH="$PWD/.ghostty-vt/native/pkgconfig"
export GOFLAGS=-tags=ghostty
if [[ $1 == vt ]]; then
	exec go test -count=1 -short ./vt/...
fi
pkgs=$(go list -test -f '{{.ForTest}} {{join .Deps " "}}' ./... ./vt/... |
	awk '$1 ~ /^(github.com\/Gaurav-Gosain\/tuios\/|tuios.dev\/vt)/ &&
	     / tuios.dev\/vt( |$)/ {print $1}' | sort -u)
if [[ ${PKGS:-all} != all ]]; then
	pkgs=$(comm -12 <(echo "$pkgs") <(tr ' ' '\n' <<<"$PKGS" | sort -u))
fi
# The same set difference handles a PR that selects just one of these two.
export SPLIT="./internal/app ./internal/session"
export LANE_PROFILE=ghostty
export LOG="$RUNNER_TEMP/ghostty.log"
case $1 in
app | session)
	export ONLY=split
	if [[ $1 == session ]]; then export LANES=8; fi
	SPLIT="./internal/$1"
	;;
rest) export ONLY=rest ;;
*) exit 2 ;;
esac
if [[ -z $pkgs ]]; then
	echo "The change affects no package that links the emulator."
	exit 0
fi
mapfile -t packages <<<"$pkgs"
scripts/go-test-lanes.sh -count=1 -short -- "${packages[@]}"
