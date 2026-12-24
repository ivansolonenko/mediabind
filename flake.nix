{
  description = "Development environment for mediabind";

  inputs = {
    # nixpkgs.url = "github:nixos/nixpkgs/nixos-unstable";
    nixpkgs.url = "github:nixos/nixpkgs/nixpkgs-25.05-darwin";
    flake-utils.url = "github:numtide/flake-utils";
  };

  outputs = { self, nixpkgs, flake-utils }:
    flake-utils.lib.eachDefaultSystem (system:
      let
        pkgs = import nixpkgs { inherit system; };
      in {
        devShells.default = pkgs.mkShell {
          packages = with pkgs; [
            go
            gopls
            gotools
            go-tools
            git
            gcc
            nodejs_24
          ];

          shellHook = ''
            export GOPATH="$PWD/.cache/go"
            export GOMODCACHE="$PWD/.cache/go-mod"
            export PATH="$PWD/.cache/bin:$PATH"
            mkdir -p "$GOPATH" "$GOMODCACHE"
          '';
        };
      }
    );
}
