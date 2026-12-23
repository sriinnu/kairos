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
- AI commands send data to a provider only when you set one up. [docs/ai.md](../docs/ai.md) says what is sent.
  API keys are stored as plain text in `.kairos/config.yaml`, so don't share that file.
- Exports and backups hold your complete hours and aren't encrypted. Keep them somewhere private.
