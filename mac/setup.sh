#!/bin/sh
# Installs Kairos for this user, without administrator rights, and connects it to
# Chrome or Edge. Run it again from a newer download to update. "Install
# Kairos.command" runs it, and so does the .pkg. The hours stay where they are.
set -eu

fail() { echo "$1" >&2; exit 1; }

[ "$(uname -s)" = Darwin ] || fail "This setup is for a Mac."
from=$(cd "$(dirname "$0")" && pwd -P)
[ -d "$from/program" ] || fail "Run this from the Kairos download."

# Before 0.11 Kairos was in ~/Kairos, with the hours in it. The browser loads the
# extension from there, so it is updated in place.
if [ -x "$HOME/Kairos/kairos" ]; then
  to="$HOME/Kairos"
else
  to="$HOME/Applications/Kairos"
  if [ -e "$to" ] && [ ! -e "$to/installed.txt" ] && [ -n "$(ls -A "$to")" ]; then
    fail "There is already a folder $to with something else in it. Rename it and run this again."
  fi
fi

case "$(uname -m)" in
  arm64) program=kairos-apple ;;
  *) program=kairos-intel ;;
esac
mkdir -p "$to"
# New files go next to the old ones first, so that a running Kairos isn't disturbed.
rm -rf "$to/extension.new"
cp -R "$from/extension" "$to/extension.new"
cp "$from/program/$program" "$to/kairos.new"
chmod +x "$to/kairos.new"
# macOS blocks downloaded programs that aren't registered with Apple. This allows
# only these files, not other downloads.
xattr -dr com.apple.quarantine "$to/kairos.new" "$to/extension.new" 2>/dev/null || true
"$to/kairos.new" --help >/dev/null 2>&1 || fail "Kairos could not start. It needs macOS 13 or later. Nothing was changed."
mv -f "$to/kairos.new" "$to/kairos"
rm -rf "$to/extension"
mv "$to/extension.new" "$to/extension"
if [ "$to" != "$HOME/Kairos" ]; then
  cp "$from/installed.txt" "$from/Remove Kairos.command" "$to/"
  chmod +x "$to/Remove Kairos.command"
  xattr -d com.apple.quarantine "$to/Remove Kairos.command" 2>/dev/null || true
fi

cd "$to"
./kairos browser install
./kairos open || echo "Install Chrome or Edge, then run this again."
