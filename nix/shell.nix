{ pkgs }:

pkgs.mkShell {
  packages = with pkgs; [
    # Go toolchain and code generation
    go_1_27
    gopls
    golangci-lint
    sqlc
    goose
    # Database client and server (tests run Postgres in Docker; this gives psql)
    postgresql_19
    # Build, lint and repo tools
    gnumake
    git
    jq
    actionlint
    hadolint
    shellcheck
    # scripts/: request signing, dev JWTs, HTTP calls
    python3
    openssl
    curl
    # web/ (points dashboard): Node 26 LTS builds, pnpm installs, bun runs scripts and unit tests
    nodejs_26
    pnpm
    bun
    # k8s/: render and schema-check the manifests (make k8s-check)
    kustomize
    kubeconform
  ];

  # Use the nix Go only. With "auto", a newer `go` line in go.mod silently downloads another
  # toolchain and the pin above stops applying.
  GOTOOLCHAIN = "local";
}
