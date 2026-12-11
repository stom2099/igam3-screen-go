#!/usr/bin/env bash
# Installer for igam3-screen-go. Run as your normal user (not with sudo):
#   bash igam3-screen-go-installer-<version>.run [--name "Moonshots"] [--tag moonshots.vn] [--brightness 50]
#   bash igam3-screen-go-installer-<version>.run --uninstall
# It also works from a folder that holds this script next to the igam3-screen-go binary.
set -euo pipefail

NAME="Moonshots"; TAG="moonshots.vn"; BRIGHTNESS=50; UNINSTALL=0
while [ $# -gt 0 ]; do
    case "$1" in
        --name) NAME="$2"; shift 2 ;;
        --tag) TAG="$2"; shift 2 ;;
        --brightness) BRIGHTNESS="$2"; shift 2 ;;
        --uninstall) UNINSTALL=1; shift ;;
        -h|--help) sed -n '2,5p' "$0"; exit 0 ;;
        *) echo "Unknown option: $1" >&2; exit 1 ;;
    esac
done

if [ "$(id -u)" = 0 ]; then
    echo "Run this as your normal user, without sudo: it asks for the sudo password when needed." >&2
    exit 1
fi
case "$NAME$TAG" in *'"'*|*'\'*|*'%'*) echo 'The name and tag cannot contain " \ or %' >&2; exit 1 ;; esac
[[ "$BRIGHTNESS" =~ ^[0-9]+$ ]] && [ "$BRIGHTNESS" -le 100 ] || { echo "--brightness must be 0-100" >&2; exit 1; }

export XDG_RUNTIME_DIR="${XDG_RUNTIME_DIR:-/run/user/$(id -u)}"
BIN="$HOME/.local/bin/igam3-screen-go"
UNIT="$HOME/.config/systemd/user/igam3-screen-go.service"
RULE=/etc/udev/rules.d/60-igam3-screen.rules

if [ "$UNINSTALL" = 1 ]; then
    systemctl --user disable --now igam3-screen-go 2>/dev/null || true
    rm -f "$BIN" "$UNIT"
    systemctl --user daemon-reload
    echo "igam3-screen-go removed."
    exit 0
fi

# Files: from the payload appended to this .run file, or next to this script
WORK=$(mktemp -d); trap 'rm -rf "$WORK"' EXIT
LINE=$(awk '/^__PAYLOAD_BELOW__$/ { print NR + 1; exit }' "$0")
if [ -n "$LINE" ]; then
    tail -n +"$LINE" "$0" | tar xz -C "$WORK"
else
    cp "$(dirname "$0")/igam3-screen-go" "$WORK/"
fi
ARCH=$(uname -m)
case "$ARCH" in x86_64) ARCH=amd64 ;; aarch64|arm64) ARCH=arm64 ;; esac
SRC="$WORK/igam3-screen-go-$ARCH"; [ -f "$SRC" ] || SRC="$WORK/igam3-screen-go"
[ -f "$SRC" ] || { echo "No igam3-screen-go binary for $ARCH in this installer." >&2; exit 1; }

echo "[1/4] Screen access (sudo): udev rule, dialout group, start at boot without login"
sudo tee "$RULE" >/dev/null <<'EOF'
# igam3-screen: the user may open the screen, ModemManager leaves it alone
SUBSYSTEM=="tty", ATTRS{idVendor}=="1a86", ATTRS{idProduct}=="5722", GROUP="dialout", MODE="0660", TAG+="uaccess", ENV{ID_MM_DEVICE_IGNORE}="1", SYMLINK+="igam3-screen"
EOF
sudo udevadm control --reload-rules
sudo udevadm trigger --subsystem-match=tty --action=change
sudo usermod -aG dialout "$USER"
sudo loginctl enable-linger "$USER"

echo "[2/4] Stopping the Python igam3-screen, if installed (only one program can drive the screen)"
systemctl --user disable --now igam3-screen 2>/dev/null || true
pkill -x igam3-screen-go 2>/dev/null || true

echo "[3/4] Installing $BIN"
install -Dm755 "$SRC" "$BIN"
mkdir -p "$(dirname "$UNIT")"
cat > "$UNIT" <<EOF
[Unit]
Description=iGam3 M1 built-in screen - light Go dashboard
StartLimitIntervalSec=0

[Service]
Type=simple
ExecStart=%h/.local/bin/igam3-screen-go -name "$NAME" -tag "$TAG" -brightness $BRIGHTNESS
Restart=always
RestartSec=5
TimeoutStopSec=10

[Install]
WantedBy=default.target
EOF

echo "[4/4] Starting the service"
systemctl --user daemon-reload
systemctl --user enable igam3-screen-go >/dev/null 2>&1
systemctl --user restart igam3-screen-go
sleep 8
if systemctl --user is-active --quiet igam3-screen-go; then
    echo "Done: the screen shows the dashboard. Settings: $UNIT"
else
    echo "The service did not start; see: journalctl --user -u igam3-screen-go -n 20" >&2
    exit 1
fi
exit 0
