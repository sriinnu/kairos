# Security

## Report a problem

Please don't open a public issue for a security problem. Use
[Report a vulnerability](https://github.com/sriinnu/kairos/security/advisories/new)
instead. Only the maintainer can read it.

Say what happens, how to repeat it, and which version and system you use.
Leave out real hours, database files, exports and API keys.

Fixes go into the newest version. Older versions don't get separate fixes.

## What Kairos protects

- Your hours stay in a database on your own computer. Kairos has no server and no account.
- The browser extension talks only to the Kairos program on the same computer.
- AI commands and the MCP `think` tool can send data to the selected provider. [docs/ai.md](../docs/ai.md) says what is sent.
  Use provider environment variables or the opt-in Kairos credential store (macOS/Windows).
  Legacy keys in `.kairos/config.yaml` are plaintext; Kairos restricts that file to mode 0600 on
  macOS/Linux. Use a private folder and check inherited ACLs, especially on Windows.
  Portable settings exclude API keys and the store switch. Backups contain database content.
  Keep credentials out of notes, model names and other fields. Kairos never looks up another
  application's login credentials. Revoke and replace any key exposed by a previous version,
  shared file or log. Check the new source with `kairos config` and restart any MCP server.
- Exports and backups hold your complete hours and aren't encrypted. Keep them somewhere private.
  On macOS and Linux, Kairos uses owner-only permissions for new data files (0600) and its
  data folders (0700). Opening the default database also restricts earlier Kairos backups and
  monthly archives in `.kairos`. Check permissions separately for older copies in custom and
  synced folders. Kairos leaves the permissions of your shared backup folder alone.
  If a link or ownership check fails, keep the original and make a regular, user-owned copy
  in a private folder before retrying.
