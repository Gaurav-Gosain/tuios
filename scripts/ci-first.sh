#!/usr/bin/env bash
# Run before the CI fan-out. Exit 75 if the wide run must decide.
set -euo pipefail
case ${GITHUB_EVENT_NAME:-} in
pull_request) base=HEAD^1 ;;
push) base=${CHANGES_BEFORE:-} ;;
*) exit 75 ;;
esac
[[ -n $base ]] && git rev-parse --verify -q "$base^{commit}" >/dev/null || exit 75
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
git diff --no-renames --name-only -z "$base" HEAD > "$work/files"
declare -A seen=()
pkgs=()
while IFS= read -r -d '' file; do
	dir=$(dirname -- "$file")
	while [[ $dir != . ]] && ! compgen -G "$dir/*.go" >/dev/null; do
		dir=$(dirname "$dir")
	done
	if [[ $dir == . || -n ${seen[$dir]:-} ]]; then continue; fi
	seen[$dir]=1
	pkgs+=("./$dir")
done < "$work/files"
if ((${#pkgs[@]} == 0)); then
	echo "No Go package changed. The wide checks cover other files."
	exit 0
fi
# Exclude packages that only build on another platform.
go list -e -f '{{if or .GoFiles .CgoFiles .TestGoFiles .XTestGoFiles}}{{.ImportPath}}{{end}}' "${pkgs[@]}" > "$work/linux"
mapfile -t linux < "$work/linux"
((${#linux[@]} > 0)) || exit 75
printf 'Check %s\n' "${linux[@]}"
# golangci-lint takes folders of one module. The wide run lints the others.
go list -e -f '{{if and .Module (or .GoFiles .CgoFiles .TestGoFiles .XTestGoFiles)}}{{if eq .Module.Dir "'"$PWD"'"}}{{.Dir}}{{end}}{{end}}' "${pkgs[@]}" > "$work/lint"
mapfile -t folders < <(sed "s|^$PWD|.|" "$work/lint")
check() {
	if ! "$@"; then
		touch "$RUNNER_TEMP/first-failed"
		return 1
	fi
}
check go test -count=1 -skip '^TestTheSuiteWritesNothingOutsideItsOwnTree$' ./internal/lint ./internal/testutil &
guards=$!
lint=
if ((${#folders[@]} > 0)); then
	check golangci-lint run --enable-only=ineffassign,errcheck "${folders[@]}" &
	lint=$!
fi
# go test compiles and vets each package before it runs its tests.
check go test -count=1 -vet=all -skip '^TestTheSuiteWritesNothingOutsideItsOwnTree$' "${linux[@]}" &
tests=$!
rc=0
for pid in "$guards" $lint "$tests"; do
	wait "$pid" || rc=1
done
exit "$rc"
