# Source checks

Tests in `internal/lint` and in some packages read the source and reject
what the compiler accepts. A failure message names the rule, the fix and the
exception marker, such as `//tuios:allow-exec <reason>`. The doc comment of
the test gives the reason for the rule. Only the `internal/lint` tests run
in the check gate. The others run with the tests of their package.

## go fix

Apply `go fix` one package at a time, and read every hunk before you keep it.
`go fix -diff ./...` in a module prints the patches. Keep the index form of a
loop that deletes from the slice it walks, and of a loop on a render path
that would copy a cell per step under `range`. Leave out the files that an
open pull request changes, and a library folder unless you move its pin.
