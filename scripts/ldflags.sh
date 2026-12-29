#!/bin/sh
# Prints the linker flags that a build of cmd/tuios adds to its own -ldflags,
# for the target that go env reports. Use it as
#
#   go build -ldflags "-s -w $(scripts/ldflags.sh)" ./cmd/tuios
#
# The default amd64 alignment is 32 bytes. Use 8 bytes for the Intel Mac
# binary to keep it under 60 MB with the release notes. Other amd64 builds
# use 16 bytes. See docs/perf.md, "Binary size budget".
#
# A -ldflags on the go command line replaces one in GOFLAGS, so this cannot
# go through scripts/goflags.sh.
set -eu
case "$(go env GOOS)/$(go env GOARCH)" in
darwin/amd64) echo "-funcalign=8" ;;
*/amd64) echo "-funcalign=16" ;;
esac
