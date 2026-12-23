#!/bin/sh
# Builds Kairos.pkg from Kairos-for-Mac.zip. Runs only on a Mac:
#   sh mac/package-pkg.sh <folder with the zip>
# With SIGN set to a "Developer ID Installer" certificate, and PROFILE to a saved
# notarytool login, the package opens on any Mac without a warning. SIGN_PROGRAM is
# the "Developer ID Application" certificate, which Apple wants on the programs too.
set -eu
out=$(cd "$1" && pwd)
version=$(sed -n 's/.*"version": "\(.*\)".*/\1/p' "$(dirname "$0")/../extension/manifest.json")
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
ditto -xk "$out/Kairos-for-Mac.zip" "$work"
mv "$work/Kairos for Mac" "$work/scripts"
if [ -n "${SIGN_PROGRAM:-}" ]; then
  codesign --force --options runtime --timestamp --sign "$SIGN_PROGRAM" "$work/scripts/program/"*
fi

# There is no payload: the package runs the same setup as the .command file.
printf '#!/bin/sh\nexec sh "$(dirname "$0")/setup.sh"\n' > "$work/scripts/postinstall"
chmod +x "$work/scripts/postinstall"
pkgbuild --nopayload --scripts "$work/scripts" --identifier com.kairos.setup --version "$version" "$work/part.pkg"
cat > "$work/distribution.xml" <<XML
<?xml version="1.0" encoding="utf-8"?>
<installer-gui-script minSpecVersion="2">
  <title>Kairos $version</title>
  <options customize="never" require-scripts="false"/>
  <domains enable_anywhere="false" enable_currentUserHome="true" enable_localSystem="false"/>
  <volume-check><allowed-os-versions><os-version min="13.0"/></allowed-os-versions></volume-check>
  <choices-outline><line choice="kairos"/></choices-outline>
  <choice id="kairos"><pkg-ref id="com.kairos.setup"/></choice>
  <pkg-ref id="com.kairos.setup" version="$version" auth="none">part.pkg</pkg-ref>
</installer-gui-script>
XML
productbuild --distribution "$work/distribution.xml" --package-path "$work" ${SIGN:+--sign "$SIGN"} "$out/Kairos.pkg"
if [ -n "${PROFILE:-}" ]; then
  xcrun notarytool submit "$out/Kairos.pkg" --keychain-profile "$PROFILE" --wait
  xcrun stapler staple "$out/Kairos.pkg"
fi
