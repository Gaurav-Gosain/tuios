#!/bin/sh
# Prints the linker flags that a build of cmd/tuios adds to its own -ldflags,
# for the GOARCH that go env reports (the environment's GOARCH wins). Use it as
#
#   go build -ldflags "-s -w $(scripts/ldflags.sh)" ./cmd/tuios
#
# On amd64 the linker aligns each function to 32 bytes. -funcalign=16 halves
# the padding and takes about 370 KB off the binary, with no measured change
# in speed. Other GOARCH values already align to 16 bytes or less, so the
# script prints nothing for them. See docs/perf.md, "Binary size budget".
#
# A -ldflags on the go command line replaces one in GOFLAGS, so this cannot
# go through scripts/goflags.sh.
set -eu
case "$(go env GOARCH)" in
amd64) echo "-funcalign=16" ;;
esac
