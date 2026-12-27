{
  description = "agent-key Linux desktop helper";
  inputs.nixpkgs.url = "https://channels.nixos.org/nixpkgs-unstable/nixexprs.tar.zst";

  outputs = { self, nixpkgs }:
    let
      systems = [ "x86_64-linux" "aarch64-linux" ];
    in {
      packages = nixpkgs.lib.genAttrs systems (system:
        let
          pkgs = nixpkgs.legacyPackages.${system};
          python = pkgs.python3.withPackages (p: [ p.pygobject3 ]);
        in {
          default = pkgs.buildGoModule {
            pname = "agent-key";
            version = "1.1.0";
            src = self;
            vendorHash = "sha256-GqAvWF4Y+fiih6hgvwJw+Lcg8FW1J6nBFJP9HnQr9Uo=";
            subPackages = [ "cmd/agentkey" ];
            nativeBuildInputs = with pkgs; [ gobject-introspection wrapGAppsHook3 ];
            buildInputs = with pkgs; [
              gtk3 webkitgtk_4_1 libayatana-appindicator gsettings-desktop-schemas
            ];
            preFixup = ''
              gappsWrapperArgs+=(--prefix PATH : "${python}/bin")
            '';
            meta.mainProgram = "agentkey";
          };
        });

      homeManagerModules.default = { config, lib, pkgs, ... }:
        let pkg = self.packages.${pkgs.stdenv.hostPlatform.system}.default;
        in {
          options.services.agent-key.enable = lib.mkEnableOption "agent-key at graphical login";
          config = lib.mkIf config.services.agent-key.enable {
            home.packages = [ pkg ];
            systemd.user.services.agent-key = {
              Unit = {
                Description = "agent-key desktop helper";
                PartOf = [ "graphical-session.target" ];
                After = [ "graphical-session-pre.target" ];
              };
              Service = {
                ExecStart = "${pkg}/bin/agentkey serve";
                Restart = "on-failure";
                RestartSec = 5;
              };
              Install.WantedBy = [ "graphical-session.target" ];
            };
          };
        };
    };
}
