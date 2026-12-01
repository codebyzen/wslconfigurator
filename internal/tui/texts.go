package tui

const hintsText = `WSL cannot install from a classic installer ISO (netinst/DVD/live). It imports a
ROOT FILESYSTEM archive (rootfs): .tar, .tar.gz, .tar.xz or .wsl. The smallest rootfs
archives are the WSL equivalent of a netinstall: a bare system with a package manager,
no kernel, no X11/GUI. You then add only what you need with apt/dnf/apk/pacman.

The "n" (new) screen downloads these for you and verifies checksums. If you prefer to
download by hand, here is what to take (always the x86_64 / amd64 build):

  DEBIAN (smallest: ~30 MB)
    docker.io/library/debian:trixie-slim  or  :bookworm-slim
      - in this app: n → Minimal base images, or n → custom → Docker Hub image
    linuxcontainers.org (with systemd, ~100 MB):
      https://images.linuxcontainers.org/images/debian/trixie/amd64/default/
      → newest dated folder → rootfs.tar.xz

  UBUNTU (~30 MB)
    https://cdimage.ubuntu.com/ubuntu-base/releases/
      → <version>/release/ → ubuntu-base-<version>-base-amd64.tar.gz
    (Ubuntu Base is "minimized": run  unminimize  if you want man pages back.)
    Full WSL image with first-run wizard: n → Microsoft catalog (Ubuntu-24.04 ...)

  ALPINE (~4 MB)
    https://alpinelinux.org/downloads/ → "Mini root filesystem" → x86_64
      → alpine-minirootfs-<ver>-x86_64.tar.gz

  FEDORA / ALMA / ROCKY / ORACLE (30-70 MB)
    docker.io/library/fedora:latest,  almalinux:10-minimal,
    rockylinux/rockylinux:10-minimal,  oraclelinux:9-slim
    (Fedora's own "Container Base" downloads are OCI archives, not plain rootfs -
     Docker Hub or linuxcontainers.org fedora/<ver> is the easy route.)

  ARCH LINUX
    https://geo.mirror.pkgbuild.com/iso/latest/ → archlinux-bootstrap-x86_64.tar.zst
      (zstd + nested root.x86_64/ folder - not directly importable), so prefer
    docker.io/library/archlinux:latest  or  linuxcontainers.org archlinux/current

  openSUSE
    docker.io/opensuse/leap:16.0  or  opensuse/tumbleweed:latest

  ANYTHING ELSE
    https://images.linuxcontainers.org/images/<distro>/<release>/amd64/default/<date>/rootfs.tar.xz
    50+ distributions: Devuan, Kali, Void, Gentoo, Mint, CentOS Stream, Amazon...

WHAT NOT TO DOWNLOAD
    *.iso, *.qcow2, *.img, cloud images (they contain a kernel/bootloader and are
    meant for VMs), "desktop"/"live" images, or rootfs.squashfs.

AFTER IMPORT
    Minimal images start as root with no user. This app's setup step can create a
    user, install sudo, write /etc/wsl.conf ([user] default=..., [boot] systemd=true)
    and fix the resolv.conf symlink that container images ship with.
`

const helpText = `MAIN SCREEN KEYS

  ↑/↓ k/j     select distribution
  enter / x   open a shell in the selected distribution (exit to come back)
  n           install a new distribution (minimal images, Microsoft catalog, file/URL)
  i           import a backup or rootfs file
  e           export (backup) to tar / tar.gz / tar.xz / vhdx
  d           delete: unregister + remove the virtual disk and the folder
  m           move the distribution's files to another folder/drive
  s           set as default distribution (the one "wsl" starts)
  t           terminate the selected distribution
  S           shut down WSL entirely (all distros + VM)
  c           (re)run setup: user, sudo, tools, systemd, wsl.conf
  p           toggle sparse VHD (auto-return freed space to Windows)
  o           open the distribution folder in Explorer
  u           re-measure space used inside (running distros only)
  r / F5      refresh
  h           where to get images and what exactly to download
  q / esc     quit

COLUMNS

  VHD SIZE    logical size of ext4.vhdx - grows as you write, never shrinks by itself
  ON DISK     space actually allocated on the Windows drive (smaller for sparse disks)
  Used inside what Linux reports with df; the gap to ON DISK is reclaimable
              (make the disk sparse with p, or compact it with Optimize-VHD/diskpart)

FORMS

  enter/tab next field · shift+tab back · esc cancel · / filters long lists

FILES

  Downloaded images are cached in %LOCALAPPDATA%\wslconfigurator\cache
  (delete that folder to free the space).
`
