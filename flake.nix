{
  description = "tripbuddy-points-service dev environment";

  # Unstable for Postgres 19 (owner decision 2026-11-23). The lock only moves through the weekly
  # update PR (.github/workflows/update-flake-lock.yml), so every bump is reviewed and CI-tested.
  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixpkgs-unstable";

  outputs =
    { self, nixpkgs, ... }:
    let
      systems = [
        "aarch64-darwin"
        "x86_64-darwin"
        "aarch64-linux"
        "x86_64-linux"
      ];
      forAllSystems = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
    in
    {
      devShells = forAllSystems (pkgs: {
        default = import ./nix/shell.nix { inherit pkgs; };
      });

      # `nix fmt` formats every nix file in the repo (treefmt with nixfmt); plain nixfmt with no
      # arguments reads stdin.
      formatter = forAllSystems (pkgs: pkgs.nixfmt-tree);

      # `nix flake check`: the dev shell builds (every tool resolves) and the nix files are formatted.
      checks = forAllSystems (pkgs: {
        devShell = self.devShells.${pkgs.stdenv.hostPlatform.system}.default;
        format = pkgs.runCommand "nix-format-check" { nativeBuildInputs = [ pkgs.nixfmt ]; } ''
          nixfmt --check ${./flake.nix} ${./nix/shell.nix}
          touch $out
        '';
      });
    };
}
