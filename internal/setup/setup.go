// Package setup turns a freshly imported minimal rootfs into a usable WSL
// distro: package index, sudo, a regular user, wsl.conf.
package setup

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"wslconfigurator/internal/wsl"
)

// Options for the first-boot setup.
type Options struct {
	User         string // empty = keep root as default user
	Password     string // empty = passwordless sudo, account password locked
	Sudo         bool
	Tools        bool // ca-certificates curl nano less bash-completion
	Systemd      bool // enable (and install if missing) systemd
	ExtraPackage string
}

var userRe = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)

// ValidateUser checks a Linux user name.
func ValidateUser(u string) error {
	if u == "" {
		return nil
	}
	if u == "root" {
		return fmt.Errorf("leave empty to use root")
	}
	if !userRe.MatchString(u) {
		return fmt.Errorf("lowercase letters, digits, '_' or '-'; must start with a letter")
	}
	return nil
}

func sq(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// prepareScript fixes things that break networking in container images:
// /etc/resolv.conf is often a dangling symlink to systemd-resolved, which
// prevents WSL from generating it. After this runs the distro must be
// restarted so WSL writes a fresh resolv.conf.
const prepareScript = `
if [ -L /etc/resolv.conf ] && [ ! -e /etc/resolv.conf ]; then
  rm -f /etc/resolv.conf && echo "removed dangling /etc/resolv.conf symlink"
fi
# hostname/hosts are managed by WSL; make sure they are not stale symlinks
[ -L /etc/hosts ] && [ ! -e /etc/hosts ] && rm -f /etc/hosts
echo prepared
`

const libScript = `
set -e
say() { printf '\n>>> %s\n' "$*"; }
PM=""
for c in apt-get apk dnf microdnf zypper pacman xbps-install; do
  if command -v "$c" >/dev/null 2>&1; then PM="$c"; break; fi
done
[ -n "$PM" ] || { echo "no known package manager found"; exit 1; }
say "package manager: $PM"
WARN=0
warn() { echo "WARNING: $*"; WARN=1; }
# Quick TCP probe so a broken network (VPN, firewall) fails in seconds
# instead of hanging the package manager for minutes.
net_ok() {
  for h in deb.debian.org dl-cdn.alpinelinux.org mirrors.fedoraproject.org; do
    if command -v curl >/dev/null 2>&1; then
      curl -s -m 8 -o /dev/null "http://$h/" && return 0
    elif command -v wget >/dev/null 2>&1; then
      timeout 8 wget -q -O /dev/null "http://$h/" 2>/dev/null && return 0
    elif [ -x /bin/bash ]; then
      timeout 8 /bin/bash -c "exec 3<>/dev/tcp/$h/80" 2>/dev/null && return 0
    else
      return 0 # no way to probe; let the package manager try
    fi
  done
  return 1
}
NET=1
say "checking network"
if net_ok; then echo "network ok"; else
  NET=0
  warn "no internet access from inside WSL (VPN or firewall?). Package installation is skipped; re-run setup later with 'c'."
fi
pm_update() {
  case "$PM" in
    apt-get) DEBIAN_FRONTEND=noninteractive apt-get update ;;
    apk) apk update ;;
    pacman)
      if [ ! -d /etc/pacman.d/gnupg ] || [ -z "$(ls -A /etc/pacman.d/gnupg 2>/dev/null)" ]; then
        pacman-key --init && pacman-key --populate
      fi
      pacman -Sy --noconfirm ;;
    xbps-install) xbps-install -Syu xbps || true ;;
    *) : ;;
  esac
}
pm_install() {
  [ $# -gt 0 ] || return 0
  case "$PM" in
    apt-get) DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends "$@" ;;
    apk) apk add --no-cache "$@" ;;
    dnf) dnf -y install --setopt=install_weak_deps=False "$@" ;;
    microdnf) microdnf -y install --setopt=install_weak_deps=0 "$@" ;;
    zypper) zypper -n install --no-recommends "$@" ;;
    pacman) pacman -S --noconfirm --needed "$@" ;;
    xbps-install) xbps-install -y "$@" ;;
  esac
}
`

// Script builds the main setup script. It degrades gracefully when there
// is no network: user, sudo rule and wsl.conf are still configured.
func Script(o Options) string {
	var b strings.Builder
	b.WriteString(libScript)

	var pkgs []string
	if o.Sudo && o.User != "" {
		pkgs = append(pkgs, "sudo")
	}
	if o.Tools {
		pkgs = append(pkgs, "ca-certificates", "curl", "nano", "less", "bash-completion")
	}
	if o.ExtraPackage != "" {
		pkgs = append(pkgs, strings.Fields(o.ExtraPackage)...)
	}
	fmt.Fprintf(&b, "PKGS=%s\n", sq(strings.Join(pkgs, " ")))
	if o.User != "" {
		// Package names that differ per family are handled in shell.
		b.WriteString(`case "$PM" in
  dnf|microdnf) { command -v useradd && command -v chpasswd; } >/dev/null 2>&1 || PKGS="$PKGS shadow-utils" ;;
  zypper) command -v useradd >/dev/null 2>&1 || PKGS="$PKGS shadow" ;;
  apk) command -v bash >/dev/null 2>&1 || PKGS="$PKGS bash" ;;
esac
`)
	}
	if o.Systemd {
		b.WriteString(`has_systemd() { [ -x /lib/systemd/systemd ] || [ -x /usr/lib/systemd/systemd ]; }
if ! has_systemd; then
  case "$PM" in
    apt-get) PKGS="$PKGS systemd systemd-sysv dbus" ;;
    dnf|microdnf|zypper|pacman) PKGS="$PKGS systemd" ;;
    *) warn "systemd is not available for $PM based distros; skipping" ;;
  esac
fi
`)
	}
	b.WriteString(`if [ "$NET" = 1 ]; then
  say 'updating package index'
  pm_update || warn "package index update failed"
  if [ -n "$PKGS" ]; then
    say "installing:$PKGS"
    pm_install $PKGS || warn "package installation failed"
  fi
elif [ -n "$PKGS" ]; then
  warn "skipped packages:$PKGS"
fi
`)

	if o.User != "" {
		fmt.Fprintf(&b, `U=%s
say "creating user $U"
SH=/bin/sh; [ -x /bin/bash ] && SH=/bin/bash
if id "$U" >/dev/null 2>&1; then
  echo "user exists"
elif command -v useradd >/dev/null 2>&1; then
  useradd -m -s "$SH" "$U"
elif command -v adduser >/dev/null 2>&1; then
  adduser -D -s "$SH" "$U"
else
  warn "no useradd/adduser in this image (needs network to install); staying root"
fi
if id "$U" >/dev/null 2>&1; then
  for g in adm wheel sudo users; do
    if grep -q "^$g:" /etc/group; then
      (command -v usermod >/dev/null 2>&1 && usermod -aG "$g" "$U") || addgroup "$U" "$g" 2>/dev/null || true
    fi
  done
`, sq(o.User))
		if o.Password != "" {
			// The password is fed through this script's stdin, never a command line.
			fmt.Fprintf(&b, "  if printf '%%s\n' %s | chpasswd; then echo 'password set'; else warn 'could not set password'; fi\n", sq(o.User+":"+o.Password))
		} else {
			b.WriteString("  (passwd -l \"$U\" >/dev/null 2>&1 || true)\n")
		}
		if o.Sudo {
			rule := "ALL=(ALL:ALL) ALL"
			if o.Password == "" {
				rule = "ALL=(ALL:ALL) NOPASSWD: ALL"
			}
			fmt.Fprintf(&b, `  mkdir -p /etc/sudoers.d
  printf '%%s %s\n' "$U" > /etc/sudoers.d/90-wsl-"$U"
  chmod 0440 /etc/sudoers.d/90-wsl-"$U"
  if [ -f /etc/sudoers ] && ! grep -Eq '^[@#]includedir /etc/sudoers.d' /etc/sudoers; then
    echo '@includedir /etc/sudoers.d' >> /etc/sudoers
  fi
  if command -v sudo >/dev/null 2>&1; then echo "sudo configured"; else warn "sudo rule written but sudo is not installed yet"; fi
`, rule)
		}
		b.WriteString("else\n  U=\"\"\nfi\n")
	}

	// wsl.conf: only reference things that actually exist.
	b.WriteString("say 'writing /etc/wsl.conf'\n[ -f /etc/wsl.conf ] && cp /etc/wsl.conf /etc/wsl.conf.bak\n{\n")
	if o.Systemd {
		b.WriteString("  if has_systemd; then printf '[boot]\nsystemd=true\n\n'; else warn 'systemd not installed, not enabled' >&2; fi\n")
	}
	if o.User != "" {
		b.WriteString("  if [ -n \"$U\" ]; then printf '[user]\ndefault=%s\n\n' \"$U\"; fi\n")
	}
	b.WriteString("  printf '[interop]\nappendWindowsPath=true\n'\n} > /etc/wsl.conf\ncat /etc/wsl.conf\n")
	b.WriteString("if [ \"$WARN\" = 1 ]; then say 'setup finished with warnings (see above)'; else say 'setup complete'; fi\n")
	return b.String()
}

// Run performs the full setup on distro: prepare, restart, main script,
// restart again so wsl.conf takes effect.
func Run(ctx context.Context, distro string, o Options, log func(string)) error {
	log("Preparing filesystem")
	if err := wsl.Script(ctx, distro, "root", prepareScript, log); err != nil {
		return fmt.Errorf("prepare: %w", err)
	}
	_ = wsl.Terminate(ctx, distro)
	if err := wsl.Script(ctx, distro, "root", Script(o), log); err != nil {
		return err
	}
	_ = wsl.Terminate(ctx, distro)
	return nil
}
