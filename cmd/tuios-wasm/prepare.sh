#!/bin/sh
# Prepares the module setup for a js/wasm build without touching go.mod, and
# prints the path of the modfile to pass to go build with -modfile.
#
# One dependency does not compile for js/wasm as released, so this copies it
# out of the module cache into .wasm-build/ and patches the copy:
#
#   github.com/creack/pty    (under xpty) has no js files, so its unix files
#                            are picked up and fail on missing ioctls. The copy
#                            treats js the way it treats windows: every call
#                            reports ErrUnsupported. The browser build never
#                            opens a pty (panes run on internal/webshell), so
#                            nothing reaches those calls. Drop this once
#                            creack/pty or xpty builds for js.
#
# go.mod and go.sum are never changed: the replace directives go into a copy,
# .wasm-build/go.wasm.mod, which only the browser build reads.
set -e
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
out="$root/.wasm-build"
export GOWORK=off
cd "$root"
mkdir -p "$out"

# -modfile does not work with go.work, so the copy replaces each Go library
# that go.work takes from this repository (such as progstatus/) with its
# folder, as go.work does. Every go command below reads the copy.
cp go.mod "$out/go.wasm.mod"
cp go.sum "$out/go.wasm.sum"
printf '\n' >>"$out/go.wasm.mod"
sed -n 's|^[[:space:]]*\./\([^[:space:]]*\)$|\1|p' go.work | while read -r dir; do
	[ "$dir" = e2e/tui ] && continue
	module=$(awk '$1 == "module" { print $2 }' "$dir/go.mod")
	printf 'replace %s => ./%s\n' "$module" "$dir" >>"$out/go.wasm.mod"
done

# go list -m prints an empty directory for a module that is not in the module
# cache yet, which is the case on a cold cache such as a fresh CI runner, so
# the module copied below is downloaded first.
go mod download -modfile "$out/go.wasm.mod" github.com/creack/pty

pty=$(go list -modfile "$out/go.wasm.mod" -m -f '{{.Dir}}' github.com/creack/pty)
rm -rf "$out/pty"
cp -R "$pty" "$out/pty"
chmod -R u+w "$out/pty"
for f in "$out"/pty/*.go; do
	sed -i.bak -e 's|^//go:build !windows\(.*\)$|//go:build !windows \&\& !js\1|' \
		-e 's|^//go:build windows$|//go:build windows \|\| js|' \
		-e '/^\/\/ +build/d' "$f"
done
rm -f "$out"/pty/*.bak
# The _windows suffix limits a file to windows whatever its build line says,
# so the unsupported StartWithSize goes in again under a js name.
cp "$out/pty/start_windows.go" "$out/pty/start_js.go"

# -modfile resolves relative replace paths against the main module root.
printf 'replace github.com/creack/pty => ./.wasm-build/pty\n' >>"$out/go.wasm.mod"
echo "$out/go.wasm.mod"
