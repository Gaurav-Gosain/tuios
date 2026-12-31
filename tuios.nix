{ pkgs, ... }:

pkgs.buildGo127Module rec {
  pname = "tuios";
  # The version is the newest docs/release-notes/vX.Y.Z.md in the tree. Each
  # release tags the commit that adds its notes, so the tag carries its own
  # version, and nothing has to be bumped after the tag (#2548).
  version =
    let
      notes = builtins.attrNames (builtins.readDir ./docs/release-notes);
      tags = builtins.filter (n: builtins.match "v[0-9]+\\.[0-9]+\\.[0-9]+" n != null) (
        map (pkgs.lib.removeSuffix ".md") notes
      );
    in
    pkgs.lib.last (builtins.sort (a: b: builtins.compareVersions a b < 0) tags);

  src = ./.;

  # Only build the main binaries; e2e/ and other packages carry
  # build tags (//go:build e2e) and are not standalone binaries.
  subPackages = [
    "cmd/tuios"
    "cmd/tuios-web"
  ];

  # The build sandbox has no network, so Go cannot fetch a newer toolchain
  # there: the nixpkgs Go must be at least the go line in go.mod (1.27.3).
  # buildGo127Module builds with go_1_27, which is 1.27.3 in the pinned
  # nixpkgs. The toolchain line in go.mod may be newer: "local" needs only
  # the go line. The default go there is still 1.26. "local" makes a Go that is too old fail with that plain message
  # instead of a failed download.
  env.GOTOOLCHAIN = "local";

  # The checks run the cmd/tuios tests. Some of them call git to check branch
  # names, and the restart plan reads the processes of a pane with ps.
  nativeCheckInputs = [
    pkgs.git
    pkgs.unixtools.ps
  ];

  nativeBuildInputs = [ pkgs.installShellFiles ];

  postInstall = pkgs.lib.optionalString (pkgs.stdenv.buildPlatform.canExecute pkgs.stdenv.hostPlatform) ''
    installShellCompletion --cmd tuios \
      --bash <($out/bin/tuios completion bash) \
      --zsh <($out/bin/tuios completion zsh) \
      --fish <($out/bin/tuios completion fish)
  '';

  # tuios --version reports the release rather than "dev". Release archives
  # spell the version without the v, and so does this.
  ldflags = [
    "-s"
    "-w"
    "-X main.version=${pkgs.lib.removePrefix "v" version}"
    "-X main.builtBy=nix"
  ];

  # tuios:allow-build The Nix package does not read
  # scripts/noinline-packages.txt yet, so it is the larger binary, as go
  # install gives. Setting GOFLAGS here broke the build in CI, and the cause
  # is not found (docs/perf.md, "Binary size budget").

  # go.work makes the app and the Go libraries in this repository (such as
  # progstatus/) one workspace, so this build uses the library folders, as CI
  # does. go mod vendor refuses a workspace, so the module derivation runs go
  # work vendor. The e2e suite and the CI plugin leave the workspace first,
  # so their dependencies stay out of the vendor directory and out of
  # vendorHash.
  postPatch = ''
    go work edit -dropuse=./e2e/tui
    go work edit -dropuse=./plugins/ci
  '';
  modBuildPhase = ''
    runHook preBuild
    go work vendor
    runHook postBuild
  '';

  # This has to be updated each time dependencies are updated.
  vendorHash = "sha256-fD6ZLz4TJ5mepl2dGYP0zn5l/hVmKd9wHe4BJVQ4gbE=";
}
