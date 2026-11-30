#!/usr/bin/env bash
# Build twist into a GPG-signed flatpak (OSTree) repo that can be served as
# static files from GitHub Pages, so `flatpak update` picks up new releases.
# Adapted from mrdon/fluffychat's flatpak/build-repo.sh.
#
# Expects the static Linux binary at packaging/flatpak/twist and the signing
# key in the gpg keyring.
# Usage: packaging/flatpak/build-repo.sh <gpg key id> <public base url> <output dir>
set -euo pipefail

KEY_ID=$1
BASE_URL=${2%/}
OUT=$3
APP_ID=io.github.mrdon.twist
HERE=$(cd "$(dirname "$0")" && pwd)

flatpak remote-add --user --if-not-exists flathub https://dl.flathub.org/repo/flathub.flatpakrepo

mkdir -p "$OUT"
flatpak-builder --user --force-clean --disable-rofiles-fuse --install-deps-from=flathub \
  --default-branch=stable --gpg-sign="$KEY_ID" --repo="$OUT/repo" \
  "$HERE/.flatpak-build" "$HERE/$APP_ID.yml"

flatpak build-update-repo --gpg-sign="$KEY_ID" --generate-static-deltas --prune \
  --title="Twist" --default-branch=stable "$OUT/repo"

GPG_KEY=$(base64 -w0 "$HERE/repo-key.gpg")

cat > "$OUT/twist.flatpakrepo" <<EOF
[Flatpak Repo]
Title=Twist
Url=$BASE_URL/repo/
Homepage=https://github.com/mrdon/twist
GPGKey=$GPG_KEY
EOF

cat > "$OUT/twist.flatpakref" <<EOF
[Flatpak Ref]
Title=Twist
Name=$APP_ID
Branch=stable
Url=$BASE_URL/repo/
SuggestRemoteName=twist
IsRuntime=false
RuntimeRepo=https://dl.flathub.org/repo/flathub.flatpakrepo
GPGKey=$GPG_KEY
EOF

cat > "$OUT/index.html" <<EOF
<!doctype html>
<meta charset="utf-8">
<title>Twist flatpak</title>
<p>Install: <code>flatpak install --user $BASE_URL/twist.flatpakref</code></p>
<p>Run: <code>flatpak run $APP_ID host[:port]</code></p>
EOF
# Pages runs Jekyll otherwise, which skips some files
touch "$OUT/.nojekyll"
