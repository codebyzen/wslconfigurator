# WSL Configurator

<div align="center">

[![Go Version](https://img.shields.io/badge/Go-1.26-blue.svg)](https://go.dev/)
[![License](https://img.shields.io/badge/license-MIT-green.svg)](LICENSE)

**Terminal UI для управления WSL-дистрибутами на Windows — установка, инспекция, экспорт/импорт, перемещение и настройка в одном приложении.**

**[English README](README.md)**

</div>

WSL Configurator — это интерактивный TUI-инструмент на [Bubble Tea](https://github.com/charmbracelet/bubbletea), который помогает просматривать, устанавливать и управлять распределениями Windows Subsystem for Linux прямо из терминала Windows.

## Возможности

###_inspection_

| Функция | Описание |
|---------|----------|
| Список дистрибутов | Имя, состояние, версия WSL, размер VHDX vs. занятое на диске, расположение, метка «default», свободное место на томе, использование файловой системы внутри (`df`, для запущенных) |
| Детали | GUID, путь к VHD, sparse-флаг, диск (свободно/всего), пользователь по умолчанию, флаги интероперабельности, Store-пакет |

### Установка

| Клавиша | Действие |
|---------|----------|
| `n` | Чистая установка из минимальных rootfs-образов (4–70 МБ) |

**Источники образов:**

| Источник | Описание |
|----------|----------|
| **Docker Hub official** | Debian slim, Ubuntu, Fedora, Alma/Rocky, Arch, Kali, openSUSE и др. |
| **Alpine mini rootfs** | Официальный ~4 МБ, musl + busybox + apk |
| **Ubuntu Base** | Canonical rootfs (~30 МБ) из cdimage.ubuntu.com |
| **linuxcontainers.org** | 50+ дистрибутов с systemd/openrc (30–150 МБ) |
| **Microsoft catalog** | `wsl --install` — полноценные образы (Ubuntu, Debian, Kali…) |
| **Произвольный** | Локальный файл, URL, любой `repo:tag` Docker Hub |

- Загрузки верифицируются по SHA256 и кэшируются в `%LOCALAPPDATA%\wslconfigurator\cache`
- Многослойные Docker-образы объединяются с корректной обработкой whiteout-файлов
| `c` | First-boot setup: пользователь + пароль, sudo, базовые утилиты, systemd, `/etc/wsl.conf` |

### Управление

| Клавиш | Действие |
|--------|----------|
| `e` / `i` | Экспорт (tar, tar.gz, tar.xz, vhdx) / Импорт |
| `d` | Удаление: unregister + удаление папки (с подтверждением по имени) |
| `m` | Перемещение на другой диск (`wsl --manage --move`) |
| `p` | Переключение sparse-режима VHDX |
| `s` / `t` / `S` | Установить default, завершить (`terminate`), полная остановка (`shutdown`) |
| `u` | Обновить метрику использования внутри |
| `r` / `f5` | Обновить список |
| `enter` / `x` | Открыть shell · `o` — проводник · `h` — откуда скачать образы · `?` — справка |

## Быстрый старт

### Предварительные требования

- **Windows 10 2004+** или **Windows 11** с установленным WSL:  
  `wsl --install --no-distribution`
- **Go 1.26+** для сборки из исходников

### Установка

```bash
# Из исходников
go build -o wslconfigurator.exe .
.\wslconfigurator.exe

# Или через Go install
go install wslconfigurator@latest
```

## Интерфейс

```
 ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
  WSL Configurator  distributions

  * NAME                 STATE       VER VHD SIZE   ON DISK  LOCATION
  ◉ debian-grolling      Running       2  2.4 GB     1.1 GB     D:\WSL\debian-grolling
    Ubuntu               Stopped       2  1.8 GB     900 MB     C:\Users\me\WSL\Ubuntu

  Details for debian-grolling:
  ┏━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━┓
  Name:         debian-grolling  (default)
  GUID:         {xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx}
  Folder:       D:\WSL\debian-grolling
  Disk image:   D:\WSL\debian-grolling\ext4.vhdx
  Size:         2.4 GB file, 1.1 GB on disk, sparse: yes (space is returned to Windows automatically)
  Drive:        45 GB free of 230 GB on D
  Used inside:  890 MB of 2.2 GB (filesystem max size)
  Default user: uid 1000
  Interop:      interop, windows-PATH, drive-mount
  ┗━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━┘

  2 distributions, 2.0 GB on disk in total. Image cache: 450 MB

  enter shell  n new  i import  e export  d delete  m move  s default  t stop  S shutdown  c setup  p sparse  o folder  u usage  r refresh  h hints  ? help  q quit
```

## Установка образов

При создании нового дистрибута (`n`) приложение предлагает выбор из нескольких источников:

### Docker Hub (сборка многослойных образов)

```
Debian 13 trixie (slim)   ~30 MB
Ubuntu 24.04 LTS          ~30 MB
Fedora (latest)            ~72 MB
AlmaLinux 10 minimal      ~31 MB
Arch Linux (base)         ~134 MB
Alpine (latest)            ~4 MB
...
```

Многослойные образы скачиваются послойно и объединяются локально с корректной обработкой OCI-whiteout файлов (`.wh.`, `.wh..wh..opq`).

### Настройка first-boot (`c`)

Скрипт установки автоматически:
1. Исправляет сломанные `/etc/resolv.conf` (частая проблема контейнерных образов)
2. Определяет пакетный менеджер (`apt-get`, `apk`, `dnf`, `zypper`, `pacman`, `xbps-install`)
3. Проверяет сеть с таймаутом 8 секунд (VPN/firewall не повесит процесс)
4. Устанавливает пакеты (graceful degradation при отсутствии интернета)
5. Создаёт пользователя, настраивает sudo, пишет `/etc/wsl.conf`

## Примечания

### Сеть и пакетный менеджер

- Установка пакетов требует интернета **внутри WSL**. VPN и `firewall=true` могут блокировать NAT-трафик
- При ошибке сети установка пакетов пропускается, пользователь и sudo настраиваются
- Перезапустить настройку можно позже клавишей `c`
- `networkingMode=mirrored` в `.wslconfig` обычно помогает

### Sparse VHDX и WSL VM

- WSL может держать диск подключённым к VM после `--terminate`
- Операции move/sparse требуют `wsl --shutdown` — форма запрашивает разрешение и показывает какие дистрибуты будут остановлены

### Microsoft Store дистрибуты

- Дистрибуты из Store (`PackageName` не пуст) нельзя перемещать или удалять через `wsl --manage`
- Для удаления Store-дистрибутов используйте Settings → Apps

## Тесты

```bash
# Юнит-тесты (merge слоёв Docker)
go test ./...

# Integration-тесты
$env:WSLCFG_TEST_DIR="C:\tmp\wslcfg"
go test -tags integration -v -timeout 60m ./internal/wsl/

# E2E-интеграция (создаёт и удаляет дистрибуты wslcfg-test-*)
$env:WSLCFG_TEST_DIR="C:\tmp\wslcfg"
go test -tags integration -v -timeout 60m ./internal/e2e/
```

Вспомогательные переменные для e2e:
- `WSLCFG_TEST_ONLY` — тестировать только указанные операции
- `WSLCFG_TEST_OFFLINE=1` — без сетевого доступа
- `WSLCFG_TEST_SHUTDOWN=1` — разрешает `wsl --shutdown`

## Архитектура

```
wslconfigurator/
├── main.go                     # Точка входа
├── internal/
│   ├── catalog/               # Источники образов, загрузка, merge Docker-слоёв
│   │   ├── catalog.go         # Список образов (Docker, Alpine, Ubuntu Base, LXC)
│   │   ├── download.go        # Загрузка с SHA256-верификацией и кэшированием
│   │   └── docker.go          # Pull Docker Hub: resolve manifest, merge layers
│   ├── setup/                 # First-boot setup (пакеты, пользователь, systemd)
│   │   └── setup.go           # Генерация shell-скрипта, обнаружение PM
│   ├── wsl/                   # Обёртки над wsl.exe и registry
│   │   ├── distro.go          # List, размеры VHDX, free space, df
│   │   ├── exec.go            # wsl.exe runner (UTF-8, pipe, streaming)
│   │   └── ops.go             # import/export/move/delete/sparse/shutdown
│   └── tui/                   # Terminal UI
│       ├── app.go             # Bubble Tea model, view, keys
│       ├── flows.go           # Пошаговые flow (install, export, delete…)
│       ├── styles.go          # Lipgloss темы
│       ├── task.go            # Background task runner
│       └── texts.go           # Help/hints тексты
```

### Ключевые решения

- **WSL_UTF8=1** — окружение для корректной UTF-8 в выводе wsl.exe
- **Нет окна консоли** — `CREATE_NO_WINDOW` для фоновых вызовов `wsl.exe`
- **Graceful degradation** — сеть внутри WSL может отсутствовать; настройка продолжается без пакетов
- **Docker layer merge** — полная поддержка OCI whiteout-маркеров, без временных распаковок

## Сравнение с ISO

WSL импортирует архив root-файловой системы, а не установочный ISO. Минимальные rootfs-образы (4–70 МБ, без GUI) — это аналог netinstall для WSL. Клавиша `h` в приложении показывает, откуда скачать образ для каждого дистрибута.

## Зависимости

| Пакет | Назначение |
|-------|------------|
| `charmbracelet/bubbletea` | TUI framework |
| `charmbracelet/bubbles` | Компоненты UI (spinner, progress) |
| `charmbracelet/huh` | Wizard-формы |
| `charmbracelet/lipgloss` | Стилизация |
