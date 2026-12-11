# igam3-screen-go

A light rewrite of the igam3-screen dashboard in Go, for the 3.5" screen of the iGam3 M1
(Turing Smart Screen / TURZX "UsbMonitor", USB `1a86:5722`, revision A), on Linux.

One static binary (~3 MB, fonts embedded), no Python, no runtime, no root.

- Reads CPU, temperature, clock speed, RAM, disk, network, uptime and load straight from `/proc` and `/sys`.
- Each value is a small region of the screen: it is redrawn and sent over USB **only when its text changes**
  (the clock: 168×50 px each second instead of the whole 480×320 frame).
- Glyphs are rasterized once and cached; the heap is capped at 16 MB.

## Quick install (one command)

As your **normal user** (not root, not `sudo`), on x86-64 or ARM64 Linux:

```bash
curl -fsSL -o /tmp/igam3-installer.run https://github.com/stom2099/igam3-screen-go/releases/download/v0.1.0/igam3-screen-go-installer-0.1.0.run && bash /tmp/igam3-installer.run
```

Add options at the end, e.g. `bash /tmp/igam3-installer.run --name "My node" --tag example.com --brightness 70`.
Uninstall: `bash /tmp/igam3-installer.run --uninstall`. All versions: [Releases](https://github.com/stom2099/igam3-screen-go/releases).

(`curl ... | bash` does not work: the installer reads its own file to unpack the binaries.)

## Install on another machine

Copy `igam3-screen-go-installer-<version>.run` to the machine (USB stick, `scp`...), then as your **normal user**
(not root, not `sudo`):

```bash
bash igam3-screen-go-installer-0.1.0.run
bash igam3-screen-go-installer-0.1.0.run --name "My node" --tag example.com --brightness 70   # other text
bash igam3-screen-go-installer-0.1.0.run --uninstall
```

No Internet and no Go needed; it works on x86-64 and ARM64 Linux. It asks for the sudo password once to:
add a udev rule so the user may open the screen (and ModemManager leaves it alone), add the user to `dialout`,
and enable lingering so the dashboard starts at boot without a login. It stops and disables the Python
`igam3-screen` service if there is one, installs `~/.local/bin/igam3-screen-go` and the user service, and starts it.
Running it again upgrades and rewrites the settings.

Make the installer (on a machine with Go): `./release.sh` → `dist/igam3-screen-go-installer-<version>.run`.

## Build

```bash
make            # needs Go 1.22+; produces ./igam3-screen-go
make preview    # writes preview.png from the live values, no screen needed
```

## Run

Only one program may drive the screen: stop the Python `igam3-screen` service first.

```bash
./igam3-screen-go -name "Moonshots" -tag moonshots.vn -brightness 50
```

| Flag | Default | |
|---|---|---|
| `-port` | `auto` | serial port, auto finds USB 1a86:5722 |
| `-brightness` | `50` | 0–100 |
| `-reverse` | `true` | upside-down landscape, as mounted in the iGam3 M1 |
| `-reset` | `true` | reset the screen at start (takes ~5 s) |
| `-name`, `-tag` | `Moonshots`, `moonshots.vn` | header text |
| `-iface` | `auto` | network interface, auto = default route |
| `-disk` | `/` | disk shown on the SSD card |
| `-interval` | `1s` | refresh interval |
| `-png FILE` | | render one frame to a PNG and exit |

On SIGTERM / Ctrl+C the screen is turned off. If the screen is unplugged, the program reconnects.

## Service

```bash
make install
systemctl --user disable --now igam3-screen     # the Python version
systemctl --user enable --now igam3-screen-go
```

Edit `~/.config/systemd/user/igam3-screen-go.service` to change the flags.

The protocol comes from [turing-smart-screen-python](https://github.com/mathoudebine/turing-smart-screen-python).
Fonts: Roboto and Roboto Mono (Apache 2.0, `fonts/LICENSE-Roboto.txt`).
# igam3-screen-go
