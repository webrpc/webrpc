{
  description = "webrpc-gen: generate typed clients and servers from a webrpc schema";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs =
    { self, nixpkgs }:
    let
      systems = [
        "x86_64-linux"
        "aarch64-linux"
        "x86_64-darwin"
        "aarch64-darwin"
      ];
      forAllSystems = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});

      # A flake can't see git tags, so builds from a tag and from master both
      # report the commit they were built from.
      version = self.shortRev or self.dirtyShortRev or "unknown";
    in
    {
      packages = forAllSystems (pkgs: {
        default = self.packages.${pkgs.stdenv.hostPlatform.system}.webrpc;

        webrpc = pkgs.buildGoModule {
          pname = "webrpc";
          inherit version;
          src = self;

          # The Nix workflow updates this on pull requests that change go.mod or
          # go.sum. By hand: set it to pkgs.lib.fakeHash, run `nix build`, and
          # copy the hash from the error.
          vendorHash = "sha256-9rJSVu4NpkLJebxH97cM0Wx/i6nRr3Ggk2mbXHDcF5Q=";

          subPackages = [
            "cmd/webrpc-gen"
            "cmd/webrpc-test"
          ];

          env.CGO_ENABLED = 0;
          ldflags = [
            "-s"
            "-w"
            "-X github.com/webrpc/webrpc.VERSION=${version}"
          ];

          # `make test` in CI covers the tests; they need tools beyond Go.
          doCheck = false;

          meta = {
            description = "Generate typed clients and servers from a webrpc schema";
            homepage = "https://webrpc.io";
            license = pkgs.lib.licenses.mit;
            mainProgram = "webrpc-gen";
          };
        };
      });

      apps = forAllSystems (
        pkgs:
        let
          webrpc = self.packages.${pkgs.stdenv.hostPlatform.system}.webrpc;
        in
        {
          default = {
            type = "app";
            program = "${webrpc}/bin/webrpc-gen";
            meta.description = "Run webrpc-gen";
          };
          webrpc-test = {
            type = "app";
            program = "${webrpc}/bin/webrpc-test";
            meta.description = "Run the webrpc interoperability test server and client";
          };
        }
      );
    };
}
