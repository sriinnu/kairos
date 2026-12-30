# Installers and stores

`sh installers/build.sh <folder> [kairos.exe]` makes `Kairos-Setup.exe`,
`Kairos-for-Mac.zip` and `kairos-extension-<version>.zip` for store preparation only.
`sh mac/package-pkg.sh <folder>` makes `Kairos.pkg` from the zip, only on a Mac.

The version is in `extension/manifest.json` and in `internal/browser/install.go`. A
test fails if they differ.

## Where things are

| | Windows | Mac |
|---|---|---|
| Program and extension | `%LOCALAPPDATA%\Programs\Kairos` | `~/Applications/Kairos` |
| Hours | `%LOCALAPPDATA%\Kairos\.kairos` | `~/Library/Application Support/Kairos/.kairos` |

- `installed.txt` next to the program makes Kairos keep the hours in the user's own
  folder. A `kairos.exe` without that file works as it always did.
- If the browser was connected to another Kairos with hours, the installer goes on
  using those hours where they are. It writes their folder into `hours-folder.txt`
  in the hours folder above, and moves nothing.
- On a Mac with the older `~/Kairos`, that folder is updated in place.
- Removing Kairos leaves the hours. Installing it again finds them.

## Updates

Build from a clean checkout. The installer pairs the bundled unpacked extension
with the native host. A source tree that has run `kairos browser install` contains
a private pairing file and cannot be packaged. Rebuild the program after editing
the extension, including its tests and documentation.

After an update, reload the Kairos card at `chrome://extensions` or
`edge://extensions`. Check that its full version matches the program. If pairing
fails, reinstall the matching release and reload its installed extension.
See the [extension guide](../extension/README.md) for recovery.

## Store distribution

The store preparation ZIP has no pairing and cannot connect to this host.
Do not publish it. A store release needs a separate enrollment flow for
store-installed copies. Registering a store ID alone does not grant access.
