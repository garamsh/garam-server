/**
 * The package repositories on the release storage (garam ADR-0376):
 * the command per system that registers one and installs the app. The
 * text is garam's `packaging/README.md`; a change there is made here.
 */

/** The file the dnf commands fetch: present once a release is out. */
export const REPOSITORY_PROBE_URL = "https://dl.garam.sh/garam/rpm/garam.repo";

export const DISTROS = ["debian", "fedora", "arch", "rhel"] as const;
export type Distro = (typeof DISTROS)[number];

export const INSTALL_COMMANDS: Record<Distro, string> = {
  debian: String.raw`curl -fsSL https://dl.garam.sh/signing-key.asc | sudo tee /etc/apt/keyrings/garam.asc >/dev/null && echo 'deb [signed-by=/etc/apt/keyrings/garam.asc arch=amd64] https://dl.garam.sh/garam/apt stable main' | sudo tee /etc/apt/sources.list.d/garam.list && sudo apt update && sudo apt install garam`,
  fedora: String.raw`sudo curl -fsSLo /etc/yum.repos.d/garam.repo https://dl.garam.sh/garam/rpm/garam.repo && sudo dnf install garam`,
  // `$arch` is pacman's own variable, written to its file unexpanded.
  arch: String.raw`curl -fsSL https://dl.garam.sh/signing-key.asc | sudo pacman-key --add - && sudo pacman-key --lsign-key 316A510DE4AEFE154CBD340202891D015243F346 && { grep -q '^\[garam\]' /etc/pacman.conf || printf '\n[garam]\nSigLevel = Required\nServer = https://dl.garam.sh/garam/arch/$arch\n' | sudo tee -a /etc/pacman.conf; } && sudo pacman -Syu garam`,
  rhel: String.raw`sudo dnf install -y epel-release && sudo dnf config-manager --set-enabled crb && sudo curl -fsSLo /etc/yum.repos.d/garam.repo https://dl.garam.sh/garam/rpm/garam.repo && sudo dnf install garam`,
};

/**
 * The system a browser says it runs on. Most Linux browsers name none,
 * so Debian and Ubuntu stands in and the visitor changes it.
 */
export function distroOf(userAgent: string | null): Distro {
  const agent = userAgent ?? "";
  if (/Ubuntu|Debian/u.test(agent)) return "debian";
  if (/Fedora/u.test(agent)) return "fedora";
  if (/Arch ?Linux/iu.test(agent)) return "arch";
  if (/Red Hat|Rocky|AlmaLinux/u.test(agent)) return "rhel";
  return "debian";
}
