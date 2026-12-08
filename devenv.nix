{ pkgs, ... }:

{
  languages.go = {
    enable = true;
    package = pkgs.go_1_26; # matches go.mod (`go 1.26`) and CI
  };

  packages = with pkgs; [
    git
    golangci-lint
    goreleaser
    jq # scripts/*.sh
    shellcheck
    gh
  ];

  # Build from go.mod alone, whatever workspace the checkout sits in.
  env.GOWORK = "off";
}
