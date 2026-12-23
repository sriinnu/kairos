# Installers and stores

`sh installers/build.sh <folder> [kairos.exe]` makes `Kairos-Setup.exe`,
`Kairos-for-Mac.zip` and `kairos-extension-<version>.zip` for both stores.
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

A store updates the extension by itself, the installer updates the program. Every
answer of the program has its version. If the program is older, the extension offers
the download. If the extension is older, it loads its files again by itself, at the
latest after 15 minutes without an open Kairos page.

## First time in the stores, in this order

The stores give the extension IDs of their own, and the program answers only IDs it
knows. So the IDs come before the installers:

1. Upload the zip to each store as a draft, without submitting it. Copy the ID.
   It has 32 letters. Chrome calls it Item ID. Edge has several IDs, take the one with
   32 letters. If Edge shows it only after publishing, add it then and build once more.
2. Put both into `ChromeStoreID` and `EdgeStoreID` in `internal/browser/install.go`.
3. Build again, and publish the installers as a release on GitHub, with
   `store/privacy-policy.md` at a public address.
4. Fill in `store/listing.md` and submit.

From then on the page after the installation has a button for each store instead of
the steps with Developer mode. Everyone who added Kairos by hand removes that card
and adds the one from the store. The hours stay, colors and reminders are set again.
