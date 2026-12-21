#!/bin/sh
set -eu

REPOSITORY="quadigen/Infrared"
VERSION="${1:-latest}"
BASE_URL="https://github.com/$REPOSITORY/releases/latest/download"
if [ "$VERSION" != "latest" ]; then
    case "$VERSION" in
        v*) TAG="$VERSION" ;;
        *) TAG="v$VERSION" ;;
    esac
    case "$TAG" in *[!A-Za-z0-9._-]*) echo "Invalid release version: $VERSION" >&2; exit 1 ;; esac
    BASE_URL="https://github.com/$REPOSITORY/releases/download/$TAG"
fi

OS="$(uname -s)"
ARCH="$(uname -m)"
case "$OS" in
    Linux)
        if [ -n "${TERMUX_VERSION:-}" ] && [ "$ARCH" = "aarch64" ]; then
            PLATFORM="android-arm64"
        else
            case "$ARCH" in
                x86_64|amd64) PLATFORM="linux-amd64" ;;
                aarch64|arm64) PLATFORM="linux-arm64" ;;
                *) echo "Unsupported Linux architecture: $ARCH" >&2; exit 1 ;;
            esac
        fi
        ;;
    Darwin)
        case "$ARCH" in
            arm64|aarch64) PLATFORM="macos-arm64" ;;
            x86_64|amd64) PLATFORM="macos-amd64" ;;
            *) echo "Unsupported macOS architecture: $ARCH" >&2; exit 1 ;;
        esac
        ;;
    FreeBSD)
        case "$ARCH" in
            x86_64|amd64) PLATFORM="freebsd-amd64" ;;
            aarch64|arm64) PLATFORM="freebsd-arm64" ;;
            *) echo "Unsupported FreeBSD architecture: $ARCH" >&2; exit 1 ;;
        esac
        ;;
    *)
        echo "Unsupported operating system: $OS" >&2
        echo "Use install.ps1 on Windows." >&2
        exit 1
        ;;
esac

ASSET="infrared-$PLATFORM.tar.gz"
TMP_DIR="$(mktemp -d "${TMPDIR:-/tmp}/infrared-install.XXXXXX")"
STAGE_DIR=""
BACKUP_DIR=""
cleanup() {
    rm -rf "$TMP_DIR"
    if [ -n "$STAGE_DIR" ]; then rm -rf "$STAGE_DIR"; fi
    if [ -n "$BACKUP_DIR" ] && [ -e "$BACKUP_DIR" ]; then
        if [ ! -e "$INSTALL_ROOT" ]; then
            mv "$BACKUP_DIR" "$INSTALL_ROOT" 2>/dev/null || true
        else
            rm -rf "$BACKUP_DIR"
        fi
    fi
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM

download() {
    url="$1"
    output="$2"
    if command -v curl >/dev/null 2>&1; then
        curl --proto '=https' --tlsv1.2 -fLsS "$url" -o "$output"
    elif command -v wget >/dev/null 2>&1; then
        wget -q "$url" -O "$output"
    else
        echo "Infrared installer requires curl or wget." >&2
        exit 1
    fi
}

echo "Downloading Infrared ($PLATFORM)..."
download "$BASE_URL/$ASSET" "$TMP_DIR/$ASSET"
download "$BASE_URL/SHA256SUMS" "$TMP_DIR/SHA256SUMS"

EXPECTED="$(awk -v name="$ASSET" '$2 == name { print $1; exit }' "$TMP_DIR/SHA256SUMS")"
if [ -z "$EXPECTED" ]; then
    echo "Release checksum is missing for $ASSET." >&2
    exit 1
fi
if command -v sha256sum >/dev/null 2>&1; then
    ACTUAL="$(sha256sum "$TMP_DIR/$ASSET" | awk '{print $1}')"
elif command -v shasum >/dev/null 2>&1; then
    ACTUAL="$(shasum -a 256 "$TMP_DIR/$ASSET" | awk '{print $1}')"
elif command -v sha256 >/dev/null 2>&1; then
    ACTUAL="$(sha256 -q "$TMP_DIR/$ASSET")"
else
    echo "Infrared installer requires sha256sum, shasum, or sha256." >&2
    exit 1
fi
if [ "$EXPECTED" != "$ACTUAL" ]; then
    echo "Checksum verification failed for $ASSET." >&2
    exit 1
fi

if [ "$PLATFORM" = "android-arm64" ]; then
    : "${PREFIX:?Termux PREFIX is not set; install Infrared inside Termux.}"
    INSTALL_ROOT="$PREFIX/lib/infrared"
    BIN_DIR="$PREFIX/bin"
else
    HOME_DIR="${HOME:?HOME is not set}"
    INSTALL_ROOT="${INFRARED_INSTALL_DIR:-$HOME_DIR/.local/lib/infrared}"
    BIN_DIR="${INFRARED_BIN_DIR:-$HOME_DIR/.local/bin}"
fi

mkdir -p "$BIN_DIR" "$(dirname "$INSTALL_ROOT")"
STAGE_DIR="$INSTALL_ROOT.new.$$"
BACKUP_DIR="$INSTALL_ROOT.backup.$$"
rm -rf "$STAGE_DIR" "$BACKUP_DIR"
mkdir -p "$STAGE_DIR"
tar -xzf "$TMP_DIR/$ASSET" -C "$STAGE_DIR"
if [ ! -f "$STAGE_DIR/infrared" ]; then
    echo "Release archive does not contain the Infrared runtime." >&2
    exit 1
fi
chmod 755 "$STAGE_DIR/infrared"

if [ -e "$INSTALL_ROOT" ]; then
    mv "$INSTALL_ROOT" "$BACKUP_DIR"
fi
if ! mv "$STAGE_DIR" "$INSTALL_ROOT"; then
    if [ -e "$BACKUP_DIR" ]; then mv "$BACKUP_DIR" "$INSTALL_ROOT"; fi
    exit 1
fi
STAGE_DIR=""
rm -rf "$BACKUP_DIR"

LAUNCHER="$BIN_DIR/infrared"
LAUNCHER_TMP="$LAUNCHER.tmp.$$"
cat > "$LAUNCHER_TMP" <<EOF
#!/bin/sh
export LD_LIBRARY_PATH="$INSTALL_ROOT\${LD_LIBRARY_PATH:+:\$LD_LIBRARY_PATH}"
export DYLD_LIBRARY_PATH="$INSTALL_ROOT\${DYLD_LIBRARY_PATH:+:\$DYLD_LIBRARY_PATH}"
exec "$INSTALL_ROOT/infrared" "\$@"
EOF
chmod 755 "$LAUNCHER_TMP"
mv "$LAUNCHER_TMP" "$LAUNCHER"

if [ "$PLATFORM" != "android-arm64" ]; then
    PATH_LINE='export PATH="'$BIN_DIR':$PATH"'
    FISH_LINE='fish_add_path "'$BIN_DIR'"'
    case "${SHELL##*/}" in
        fish)
            mkdir -p "$HOME/.config/fish"
            RC_FILES="$HOME/.config/fish/config.fish"
            LINE="$FISH_LINE"
            ;;
        zsh)
            RC_FILES="$HOME/.zshrc"
            LINE="$PATH_LINE"
            ;;
        bash)
            RC_FILES="$HOME/.bashrc $HOME/.profile"
            LINE="$PATH_LINE"
            ;;
        *)
            RC_FILES="$HOME/.profile"
            LINE="$PATH_LINE"
            ;;
    esac
    for rc_file in $RC_FILES; do
        mkdir -p "$(dirname "$rc_file")"
        touch "$rc_file"
        if ! grep -Fq "$LINE" "$rc_file"; then
            printf '\n%s\n' "$LINE" >> "$rc_file"
        fi
    done
fi

echo "Infrared was installed successfully."
echo "Runtime: $INSTALL_ROOT/infrared"
echo "Command: $LAUNCHER"
if [ "$PLATFORM" = "android-arm64" ]; then
    echo "Run: infrared path/to/script.luau"
else
    case ":$PATH:" in
        *":$BIN_DIR:"*) echo "Run: infrared path/to/script.luau" ;;
        *) echo "Open a new terminal (or add $BIN_DIR to PATH), then run: infrared path/to/script.luau" ;;
    esac
fi
