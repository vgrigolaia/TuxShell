# Security policy

## Reporting a problem

Please don't open a public issue for a security problem. Report it privately on GitHub instead:
**[Security → Report a vulnerability](https://github.com/vgrigolaia/TuxShell/security/advisories/new)**.

Please include the TuxShell version, how you installed it, and the steps that show the problem. You'll get an answer
as soon as possible. Once a fix is out, the advisory is published with credit to you, unless you'd rather stay anonymous.

## Supported versions

Fixes go into the newest release. Please update before reporting: Preferences → About shows your version, and
the [releases page](https://github.com/vgrigolaia/TuxShell/releases) shows the newest.

## How TuxShell handles secrets

The design (system OpenSSH, no secrets in the host database or exports, passwords only in the system keyring or
your password manager) is described in the README under
[Passwords and security](README.md#passwords-and-security).
