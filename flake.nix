{
  description = "nixava";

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
          version = "0.1.0";
          src = ./.;
          vendorHash = "sha256-SyGX4R4X7uFiZlmpa7wD1MDFF3tNw/cjg2XWUiCqX7E=";
          meta = {
            description = "NixOS package search TUI";
            license = pkgs.lib.licenses.mit;
          };
        };
      });
}
