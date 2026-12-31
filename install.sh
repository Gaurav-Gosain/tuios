#!/usr/bin/env bash

# TUIOS Installation Script
# Usage: curl -fsSL https://raw.githubusercontent.com/Gaurav-Gosain/tuios/main/install.sh | bash

set -e

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m' # No Color

# GitHub repository
REPO="Gaurav-Gosain/tuios"
BINARY_NAME="tuios"

# Print colored output
print_info() {
    printf "${BLUE}ℹ${NC} %s\n" "$1"
}

print_success() {
    printf "${GREEN}✓${NC} %s\n" "$1"
}

print_error() {
    printf "${RED}✗${NC} %s\n" "$1"
}

print_warning() {
    printf "${YELLOW}!${NC} %s\n" "$1"
}

# Detect OS
detect_os() {
    case "$(uname -s)" in
        # Termux on Android. A Linux build there stops with SIGSYS, because
        # Android blocks a system call that Go uses on Linux.
        Linux*)     if [ "$(uname -o 2>/dev/null)" = "Android" ]; then OS="Android"; else OS="Linux"; fi;;
        Darwin*)    OS="Darwin";;
        CYGWIN*|MINGW*|MSYS*) OS="Windows";;
        FreeBSD*)   OS="Freebsd";;
        OpenBSD*)   OS="Openbsd";;
        *)          OS="UNKNOWN";;
    esac
    echo "$OS"
}

# Detect architecture
detect_arch() {
    ARCH=$(uname -m)
    case $ARCH in
        x86_64)  echo "x86_64";;
        amd64)   echo "x86_64";;
        arm64)   echo "arm64";;
        aarch64) echo "arm64";;
        armv7l|armv8l)  echo "armv7";;
        armv6l)  echo "armv6";;
        i386|i686) echo "i386";;
        *)       echo "unknown";;
    esac
}

# PowerShell and cmd run "bash" as WSL's bash.exe, which reports Linux, so a
# Windows user would get the Linux build installed into their WSL distro. Run
# from a shell inside WSL, bash's parent is that shell; run from Windows, it is
# the WSL launcher (init on WSL 1, Relay or SessionLeader on WSL 2).
launched_from_windows() {
    grep -qi microsoft /proc/sys/kernel/osrelease 2>/dev/null || return 1
    case "$(cat "/proc/$PPID/comm" 2>/dev/null)" in
        init|Relay*|SessionLeader) return 0;;
        *) return 1;;
    esac
}

# Bash 3.2 keeps the backslashes in a literal replacement inside double quotes.
PS_DOUBLE_APOSTROPHE="''"

# Install the Windows build for this user: the .exe goes in
# %LOCALAPPDATA%\Programs\tuios, and that folder goes on the user PATH, which
# every terminal opened afterwards picks up. Runs from Git Bash, MSYS2, Cygwin,
# or WSL started from Windows, all of which can call powershell.exe.
install_windows() {
    if ! command -v powershell.exe &> /dev/null; then
        print_error "powershell.exe not found, so the Windows install cannot continue"
        print_info "Download the Windows archive from https://github.com/${REPO}/releases/latest"
        exit 1
    fi

    LOCAL_APPDATA=$(powershell.exe -NoProfile -NonInteractive -Command "[Environment]::GetFolderPath('LocalApplicationData')" < /dev/null | tr -d '\r')
    WIN_DIR="${LOCAL_APPDATA}\\Programs\\tuios"
    if command -v wslpath &> /dev/null; then
        INSTALL_DIR=$(wslpath -u "$WIN_DIR")
    else
        INSTALL_DIR=$(cygpath -u "$WIN_DIR")
    fi

    print_info "Installing to $WIN_DIR..."
    mkdir -p "$INSTALL_DIR"
    mv -f "$TMP_DIR/$BINARY_NAME.exe" "$INSTALL_DIR/$BINARY_NAME.exe"
    print_success "Installed $BINARY_NAME.exe to $WIN_DIR"

    # The user PATH is read and written in the registry as it is stored, so
    # entries such as %USERPROFILE%\bin stay unexpanded. Setting a variable
    # through [Environment] afterwards tells open programs (Explorer, Windows
    # Terminal) that the environment changed.
    PS_SCRIPT='
        $key = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey("Environment", $true)
        $path = $key.GetValue("Path", "", "DoNotExpandEnvironmentNames")
        $entries = @($path -split ";" | Where-Object { $_ })
        if ($entries -notcontains $dir) {
            $key.SetValue("Path", (($entries + $dir) -join ";"), "ExpandString")
            [Environment]::SetEnvironmentVariable("TUIOS_INSTALL", "1", "User")
            [Environment]::SetEnvironmentVariable("TUIOS_INSTALL", $null, "User")
            "added"
        }'
    ADDED=$(powershell.exe -NoProfile -NonInteractive -Command "\$dir = '${WIN_DIR//\'/$PS_DOUBLE_APOSTROPHE}'; $PS_SCRIPT" < /dev/null | tr -d '\r')
    if [ "$ADDED" = "added" ]; then
        print_success "Added $WIN_DIR to your user PATH"
        print_info "Open a new terminal for the PATH change to take effect"
    fi

    print_success "Installation complete!"
    echo ""
    "$INSTALL_DIR/$BINARY_NAME.exe" --version < /dev/null
}

# Get latest release version from GitHub API
get_latest_version() {
    local release tag
    if ! release=$(download_file "https://api.github.com/repos/${REPO}/releases/latest" -); then
        print_error "Cannot get the latest release. Check your connection and try again." >&2
        exit 1
    fi
    tag=$(printf '%s\n' "$release" | sed -nE 's/.*"tag_name"[[:space:]]*:[[:space:]]*"([^"]+)".*/\1/p')
    if [[ -z "$tag" || "$tag" == *$'\n'* ]]; then
        print_error "Cannot read the release tag from GitHub. Try again later." >&2
        exit 1
    fi
    printf '%s\n' "$tag"
}

# Download file
download_file() {
    URL=$1
    OUTPUT=$2

    if command -v curl &> /dev/null; then
        curl -fsSL "$URL" -o "$OUTPUT"
    elif command -v wget &> /dev/null; then
        wget -qO "$OUTPUT" "$URL"
    else
        print_error "Neither curl nor wget found"
        exit 1
    fi
}

# Print the sha256 of a file, with whichever tool this system has.
sha256_of() {
    if command -v sha256sum &> /dev/null; then
        sha256sum "$1" | cut -d' ' -f1
    elif command -v shasum &> /dev/null; then
        shasum -a 256 "$1" | cut -d' ' -f1
    elif command -v sha256 &> /dev/null; then
        sha256 -q "$1"
    else
        return 1
    fi
}

# Check the archive against the release's checksums.txt. A release without the
# file, or an archive it does not list, stops the install: the archive is
# about to be run, and an unchecked download is the one thing not to run.
verify_checksum() {
    ARCHIVE=$1
    NAME=$2
    SUMS="$TMP_DIR/checksums.txt"

    if ! download_file "https://github.com/${REPO}/releases/download/${VERSION}/checksums.txt" "$SUMS"; then
        print_error "Failed to download checksums.txt for ${VERSION}"
        exit 1
    fi

    EXPECTED=$(awk -v name="$NAME" '$2 == name { print $1 }' "$SUMS")
    if [ -z "$EXPECTED" ]; then
        print_error "checksums.txt does not list $NAME"
        exit 1
    fi

    if ! ACTUAL=$(sha256_of "$ARCHIVE"); then
        print_error "Cannot verify the download. Install sha256sum, shasum or sha256 and try again."
        exit 1
    fi

    if [ "$EXPECTED" != "$ACTUAL" ]; then
        print_error "Checksum mismatch for $NAME"
        print_info "Expected: $EXPECTED"
        print_info "Got:      $ACTUAL"
        exit 1
    fi
    print_success "Checksum verified"
}

# Main installation
main() {
    print_info "Installing TUIOS..."
    echo ""

    # Detect system
    OS=$(detect_os)
    ARCH=$(detect_arch)
    if [[ "$OS/$ARCH" == Darwin/x86_64 && $(sysctl -in sysctl.proc_translated 2>/dev/null) == 1 ]]; then
        ARCH=arm64
    fi

    if [ "$OS" = "Linux" ] && launched_from_windows; then
        OS="Windows"
        print_info "This bash is WSL, started from Windows, so the Windows build is installed."
        print_info "To install into WSL instead, run this command from a WSL shell."
    fi

    print_info "Detected OS: $OS"
    print_info "Detected Architecture: $ARCH"

    # Check if OS/arch is supported
    if [ "$OS" = "UNKNOWN" ] || [ "$ARCH" = "unknown" ]; then
        print_error "Unsupported OS or architecture: $OS/$ARCH"
        exit 1
    fi

    if [ "$OS" = "Android" ] && [ "$ARCH" != "arm64" ]; then
        print_error "On Android, TUIOS runs only on 64-bit ARM (arm64). This device reports $ARCH."
        print_info "A 64-bit phone can show a 32-bit ARM name when Termux is the 32-bit app."
        exit 1
    fi

    case "$OS/$ARCH" in
        Darwin/i386|Darwin/armv*|Windows/arm*|Freebsd/armv*|Openbsd/armv*)
            print_error "No build of $BINARY_NAME is available for $OS/$ARCH."
            print_info "Check the available builds at https://github.com/${REPO}/releases/latest."
            exit 1
            ;;
    esac

    # Get latest version
    print_info "Fetching latest release..."
    VERSION=$(get_latest_version)
    print_success "Latest version: $VERSION"

    # Construct download URL
    # Format: tuios_0.0.6_Linux_x86_64.tar.gz
    # Note: GoReleaser uses version without 'v' prefix in filenames
    VERSION_NO_V="${VERSION#v}"  # Remove leading 'v' from version

    if [ "$OS" = "Darwin" ]; then
        OS_FORMATTED="Darwin"
    else
        OS_FORMATTED="$OS"
    fi

    ARCHIVE_NAME="${BINARY_NAME}_${VERSION_NO_V}_${OS_FORMATTED}_${ARCH}.tar.gz"
    DOWNLOAD_URL="https://github.com/${REPO}/releases/download/${VERSION}/${ARCHIVE_NAME}"

    # Create temporary directory
    TMP_DIR=$(mktemp -d)
    trap 'rm -rf -- "$TMP_DIR"' EXIT

    print_info "Downloading $ARCHIVE_NAME..."
    if ! download_file "$DOWNLOAD_URL" "$TMP_DIR/$ARCHIVE_NAME"; then
        print_error "Failed to download release"
        print_info "URL: $DOWNLOAD_URL"
        exit 1
    fi
    print_success "Downloaded successfully"

    verify_checksum "$TMP_DIR/$ARCHIVE_NAME" "$ARCHIVE_NAME"

    # Extract archive
    print_info "Extracting archive..."
    tar -xzf "$TMP_DIR/$ARCHIVE_NAME" -C "$TMP_DIR"
    print_success "Extracted successfully"

    if [ "$OS" = "Windows" ]; then
        install_windows
        local program="& '${WIN_DIR//\'/$PS_DOUBLE_APOSTROPHE}\\$BINARY_NAME.exe'"
        print_info "To start TUIOS, run this command in PowerShell."
        printf '  %s\n' "$program"
        print_info "For help, run this command in PowerShell."
        printf '  %s --help\n' "$program"
        return
    else
        install_unix
    fi

    echo ""
    print_info "To start TUIOS, simply run: $BINARY_NAME"
    print_info "For help, run: $BINARY_NAME --help"
}

install_unix() {
    # Determine installation directory
    if [[ -w /usr/local/bin && ! -L "/usr/local/bin/$BINARY_NAME" ]]; then
        INSTALL_DIR="/usr/local/bin"
    elif [ -w "$HOME/.local/bin" ]; then
        INSTALL_DIR="$HOME/.local/bin"
        mkdir -p "$INSTALL_DIR"
    else
        INSTALL_DIR="$HOME/bin"
        mkdir -p "$INSTALL_DIR"
    fi

    local candidate="$TMP_DIR/$BINARY_NAME"
    if [[ ${OS:-} == Darwin ]] && xattr -p com.apple.quarantine "$candidate" &>/dev/null; then
        print_error "macOS marked $BINARY_NAME for quarantine. Review the download before you install it."
        exit 1
    fi
    chmod +x "$candidate"
    if [[ ${OS:-} == Darwin ]] && ! "$candidate" --version </dev/null >/dev/null; then
        print_error "The new $BINARY_NAME cannot start. Check the download and try again."
        exit 1
    fi

    if [[ -L "$INSTALL_DIR/$BINARY_NAME" ]]; then
        print_error "$INSTALL_DIR/$BINARY_NAME is a symbolic link. Update it with its package manager or move the link first."
        exit 1
    fi

    # Install binary
    print_info "Installing to $INSTALL_DIR..."

    if [ -w "$INSTALL_DIR" ]; then
        mv "$TMP_DIR/$BINARY_NAME" "$INSTALL_DIR/$BINARY_NAME"
    else
        print_info "Need sudo permissions to install to $INSTALL_DIR"
        sudo mv "$TMP_DIR/$BINARY_NAME" "$INSTALL_DIR/$BINARY_NAME"
    fi

    print_success "Installed $BINARY_NAME to $INSTALL_DIR"

    local installed="$INSTALL_DIR/$BINARY_NAME" current
    current=$(command -v "$BINARY_NAME" || true)
    if [[ "$current" -ef "$installed" ]]; then
        print_info "If you used $BINARY_NAME in this Bash session, run this command."
        print_info "  hash -r"
    else
        if [[ -n "$current" ]]; then
            print_warning "Your shell finds $current first."
        else
            print_warning "Your PATH does not include $INSTALL_DIR."
        fi
        print_info "Put $INSTALL_DIR first in your PATH."
        print_info "  export PATH=$(printf '%q' "$INSTALL_DIR"):\"\$PATH\""
    fi

    "$installed" --version < /dev/null
}

# Run main installation
main
