{
  description = "nixava - TUI for searching the Nix ecosystem";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixpkgs-unstable";
    flake-utils.url = "github:numtide/flake-utils";
  };

  outputs = { self, nixpkgs, flake-utils }:
    flake-utils.lib.eachDefaultSystem (system:
      let
        pkgs = nixpkgs.legacyPackages.${system};
      in
      {
        packages.default = pkgs.buildGoModule {
          pname = "nixava";
          version = "0.2.0";
          src = ./.;
          vendorHash = "sha256-9Emf1+or1V/RetSWW/3u5yoIzrgIfXuHetebxWK8puQ=";
          meta = {
            description = "TUI for searching the Nix ecosystem";
            homepage = "https://github.com/Shroudmoa/nixava";
            license = pkgs.lib.licenses.mit;
            mainProgram = "nixava";
          };
        };
      });
}
