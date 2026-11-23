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
  ];

  # Use the nix Go only. With "auto", a newer `go` line in go.mod silently downloads another
  # toolchain and the pin above stops applying.
  GOTOOLCHAIN = "local";
}
