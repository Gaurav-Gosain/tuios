# Go libraries in this repository

The `tuios.dev/...` modules in `go.work` are libraries. `go.work` makes the
app, `e2e/tui` and each library one workspace, so one pull request can change
a library and the app. `go.mod` pins each library at a commit or a tag.

After a change to a library folder, commit it, then move the pin:

```bash
GOWORK=off go get tuios.dev/progstatus@<commit>
scripts/library-pins.sh sync    # point go.work at the pin, tidy both modules
scripts/library-pins.sh check   # what CI and the release check
```

A pin move also changes the Nix `vendorHash` in `tuios.nix`. The
nix-vendor-hash job prints the new hash.

Rebase a branch that moves a pin right before it lands, then move the pin
again to the library commit on the rebased branch. The rebase gives that
commit a new hash, so the old pin names a commit that main does not hold.

A new library joins `go.work` first. It gets its pin with the first change
that imports it, because `go mod tidy` drops a requirement that nothing
imports.

A library tag has the folder as a prefix, such as `progstatus/v0.1.0`.
Tagging is the maintainer's call.
