#!/bin/bash
# Publishes the apps as a GitHub release, from which installed apps update themselves.
# First push the new version, run the "Aplikacja na komputer" workflow, and build the
# Android and CachyOS packages into release/. Then: ./release.sh <workflow run id>
#
# Signing happens here, so the keys never leave this computer:
#   release/updater.key       desktop apps
#   release/android.keystore  Android
# Without them installed apps cannot be updated any more. Keep a backup.
set -euo pipefail
cd "$(dirname "$0")"
run=$1
version=$(node -p 'require("./frontend/package.json").version')
repo=$(gh repo view --json nameWithOwner -q .nameWithOwner)
commit=$(gh run view "$run" --json headSha,conclusion -q 'select(.conclusion == "success").headSha')
[ -n "$commit" ] || { echo "Budowanie $run się nie powiodło." >&2; exit 1; }

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
gh run download "$run" -D "$work/ci"
mkdir "$work/out"
take() { # <file name pattern> <published name>
  local found
  found=$(find "$work/ci" release -name "$1")
  [ "$(wc -l <<<"$found")" = 1 ] && [ -n "$found" ] || { echo "Oczekiwano jednego pliku $1, jest: $found" >&2; exit 1; }
  cp "$found" "$work/out/$2"
}
take "*_${version}_*-setup.exe" "panel-vps-$version-windows-setup.exe"
take "*_${version}_*.dmg" "panel-vps-$version-macos.dmg"
take "*.app.tar.gz" "panel-vps-$version-macos.app.tar.gz"
take "*_${version}_*.AppImage" "panel-vps-$version-linux.AppImage"
take "*_${version}_*.deb" "panel-vps-$version-linux.deb"
take "*-${version}-*.rpm" "panel-vps-$version-linux.rpm"
take "panel-vps-$version-*.pkg.tar.zst" "panel-vps-$version-arch.pkg.tar.zst"
take "panel-vps.apk" "panel-vps-$version-android.apk"
unzip -p "$work/out/panel-vps-$version-android.apk" assets/tauri.conf.json | grep -q "\"version\":\"$version\"" ||
  { echo "release/panel-vps.apk nie jest w wersji $version." >&2; exit 1; }

entries=
add() { # <platform> <published name>
  local sig=
  if [ "$1" != android-aarch64 ]; then # Android checks the APK's own signature
    [ -f "$work/out/$2.sig" ] || (cd frontend && npx tauri signer sign -f ../release/updater.key -p '' --app-version "$version" "$work/out/$2" >/dev/null)
    sig=$(<"$work/out/$2.sig")
  fi
  entries+="${entries:+,}\"$1\":{\"url\":\"https://github.com/$repo/releases/download/v$version/$2\",\"signature\":\"$sig\"}"
}
add windows-x86_64 "panel-vps-$version-windows-setup.exe"
add darwin-aarch64 "panel-vps-$version-macos.app.tar.gz"
add linux-x86_64 "panel-vps-$version-linux.AppImage"
add linux-x86_64-deb "panel-vps-$version-linux.deb"
add linux-x86_64-rpm "panel-vps-$version-linux.rpm"
add linux-x86_64-pacman "panel-vps-$version-arch.pkg.tar.zst"
add android-aarch64 "panel-vps-$version-android.apk"
rm -f "$work"/out/*.sig
node -e 'const [v,p]=process.argv.slice(1); console.log(JSON.stringify({version:v,pub_date:new Date().toISOString(),platforms:JSON.parse(`{${p}}`)},null,2))' "$version" "$entries" >"$work/out/latest.json"

if [ "${2:-}" = --dry-run ]; then
  cp -r "$work/out" "$3"
  exit
fi
# A draft until everything is uploaded, so nobody sees half a release.
gh release create "v$version" "$work"/out/* --draft --target "$commit" --title "Panel VPS $version" --notes "Aplikacje na komputer i Androida."
gh release edit "v$version" --draft=false --latest
