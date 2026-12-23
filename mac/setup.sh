#!/bin/sh
# Puts Kairos in ~/Kairos and connects it to Chrome or Edge. Run it again from a
# newer download to update. Your hours are in ~/Kairos/.kairos and stay.
set -eu

fail() { echo "$1" >&2; exit 1; }

[ "$(uname -s)" = Darwin ] || fail "This setup is for a Mac."
from=$(cd "$(dirname "$0")" && pwd -P)
to="$HOME/Kairos"

if [ -d "$from/program" ]; then
  # Never mix with a folder of the same name that isn't Kairos.
  if [ -e "$to" ] && [ ! -x "$to/kairos" ] && [ -n "$(ls -A "$to")" ]; then
    fail "There is already a folder $to with something else in it. Rename it and run this again."
  fi
  case "$(uname -m)" in
    arm64) program=kairos-apple ;;
    *) program=kairos-intel ;;
  esac
  mkdir -p "$to/.kairos"
  # New files go next to the old ones first, so that a running Kairos isn't disturbed.
  rm -rf "$to/extension.new"
  cp -R "$from/extension" "$to/extension.new"
  cp "$from/program/$program" "$to/kairos.new"
  chmod +x "$to/kairos.new"
  # macOS blocks downloaded programs that aren't registered with Apple. This
  # allows only these files, not other downloads.
  xattr -dr com.apple.quarantine "$to/kairos.new" "$to/extension.new" 2>/dev/null || true
  mv -f "$to/kairos.new" "$to/kairos"
  rm -rf "$to/extension"
  mv "$to/extension.new" "$to/extension"
  cp "$0" "$to/setup.sh"
fi

cd "$to"
./kairos browser install || fail "Kairos could not start. It needs macOS 13 or later."
printf %s "$to/extension" | pbcopy 2>/dev/null || true

echo
echo "Now add the extension, only the first time:"
echo "  1. Open chrome://extensions in Chrome, or edge://extensions in Edge."
echo "  2. Turn on Developer mode."
echo "  3. Choose Load unpacked, press Cmd+Shift+G, paste with Cmd+V and choose the folder."
echo "     It is $to/extension"
echo
echo "After an update, press the round arrow on the Kairos card there instead."
open -a "Google Chrome" "chrome://extensions" 2>/dev/null || open -a "Microsoft Edge" "edge://extensions" 2>/dev/null || true
