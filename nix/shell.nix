{ pkgs }:

let
  # Go 1.27.5 has the stdlib fixes govulncheck asks for; the locked nixpkgs has 1.27.3, unstable
  # 1.27.4. Same derivation, newer source. Drop this once the weekly flake update brings 1.27.5.
  go = pkgs.go_1_27.overrideAttrs (
    final: prev: {
      version = "1.27.5";
      src = pkgs.fetchurl {
        url = "https://go.dev/dl/go${final.version}.src.tar.gz";
        hash = "sha256-cri6xmlmaxpycG8HA7q/iTbzFhg6/UzcR5rbKlmzR3k=";
      };
    }
  );

  # web/ pins bun 1.4.5 (package.json packageManager); the locked nixpkgs has 1.4.4. Same
  # derivation, newer release zips. Drop this once the weekly flake update brings bun >= 1.4.5.
  bun = pkgs.bun.overrideAttrs (
    final: prev: {
      version = "1.4.5";
      src = final.passthru.sources.${pkgs.stdenvNoCC.hostPlatform.system};
      passthru = prev.passthru // {
        sources =
          let
            zip =
              name: hash:
              pkgs.fetchurl {
                url = "https://github.com/oven-sh/bun/releases/download/bun-v${final.version}/bun-${name}.zip";
                inherit hash;
              };
          in
          {
            "aarch64-darwin" = zip "darwin-aarch64" "sha256-tda8LhPK8U5XyJZh6J79Bz/xYWW0G/5DiCYWQQYJzRA=";
            "x86_64-darwin" = zip "darwin-x64" "sha256-pJcud4zOS2oZTX0onzJqphV21x2At6U+naLzc5Vm5f0=";
            "aarch64-linux" = zip "linux-aarch64" "sha256-GGVqO/DqVkH1eWrkITt1JVV5pwoP3tLzN5M3hVaM34Q=";
            "x86_64-linux" = zip "linux-x64-baseline" "sha256-3LI6GKHC//EtV7zvaW27tC62f94p9DgW7LWVRZokxGM=";
          };
      };
    }
  );
in
pkgs.mkShell {
  packages = with pkgs; [
    # Go toolchain and code generation
    go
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
    # web/ (points dashboard): bun installs and runs scripts and unit tests; Node 26 LTS runs the
    # Node-only tools (Vite, Playwright, the budget script)
    nodejs_26
    bun
    # k8s/: render and schema-check the manifests (make k8s-check)
    kustomize
    kubeconform
  ];

  # Use the nix Go only. With "auto", a newer `go` line in go.mod silently downloads another
  # toolchain and the pin above stops applying.
  GOTOOLCHAIN = "local";
}
