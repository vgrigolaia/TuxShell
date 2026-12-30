# TuxShell

A free, open-source SSH and remote desktop connection manager for Linux, and for macOS and Windows (both beta).

TuxShell keeps your hosts in one place and connects with the system `ssh`, so your
`~/.ssh/config`, keys, agents and jump hosts work as they already do. Passwords can come from
1Password, KeePassXC or your system keyring, never from TuxShell's own files.

On Debian, Ubuntu, Fedora and RHEL, install it with `apt install tuxshell` or `dnf install tuxshell` from
its signed package repository, and your system keeps it up to date ([Install](#install)). On macOS and Windows,
download it from the releases page. A few things work differently on Windows: see [TuxShell on Windows](#tuxshell-on-windows).

Website: [tuxshell.io](https://tuxshell.io)

## Screenshots

![Split view with the open tabs and hosts in the left panel](docs/screenshots/split-view.png)
*Split view: open tabs and hosts in the left panel, up to eight panes per tab.*

![Home with your hosts, grouped and with live status](docs/screenshots/home.png)
*Home: your hosts by group, with status, search and quick connect.*

![Ctrl+K with three hosts selected and the Open 3 in split button](docs/screenshots/quick-select.png)
*Open several hosts at once: select them in Ctrl+K, then open them side by side in one tab or each in its own tab.*

![Adding a remote desktop host](docs/screenshots/remote-desktop.png)
*Remote desktops (RDP) sit next to your SSH hosts, with an SSH jump host if you need one.*

![File panel next to a terminal](docs/screenshots/files.png)
*File browser beside the terminal: upload, download, rename and edit.*

![A terminal with red command marks on its scrollbar](docs/screenshots/command-marks.png)
*Command marks: a red mark on the scrollbar for each command; click one to jump back to where its output began.*

![Light theme](docs/screenshots/light-theme.png)
*The light theme.*

![Preferences, Appearance, with the theme cards](docs/screenshots/themes.png)
*15 themes: pick a dark and a light one, set your own accent colour, or import a VS Code theme.*

![Sync & Teams with two teams, Acme and TuxShell, on one account](docs/screenshots/teams-several-companies.png)
*Teams (beta): one account can be in the teams of several companies.*

![Sharing a group of hosts with a team: what everyone will see, and what stays on this computer](docs/screenshots/teams-share-group.png)
*Share a host or a whole group with a team; your password and key file stay on your computer.*

![TuxShell on macOS](docs/screenshots/macos.png)
*On macOS (beta): the system's window buttons and ⌘ shortcuts.*

## Features

- **Home**: a start page with your hosts, snippets and tunnels. Double-click Hosts to
  open the host list next to your sessions.
- **Hosts**: saved hosts with groups, tags, jump hosts (ProxyJump, see
  [Jump hosts](#jump-hosts)) and identity files.
  Filter, bulk select and delete. Optional operating system per host, shown with its logo
  (Ubuntu, Debian, RHEL, AlmaLinux, Rocky, Fedora, Proxmox and more). The host editor's
  Detect button fills it in when you click it: with a session open to the host it reads
  `/etc/os-release` through that connection (`cat /etc/os-release`, nothing else); otherwise it
  reads the greeting the ssh server sends before login, which names Ubuntu, Debian, FreeBSD and
  Windows. TuxShell never runs it by itself.
  Hosts without a saved user ask for one when you connect, with an option to save it.
- **Host status**: a dot shows which hosts answer ping (up, slow or down). Checked with
  ICMP, never by opening SSH connections; can be turned off. Test a host's login from its form.
- **Quick connect** (Ctrl+K, ⌘K on macOS): fuzzy search your hosts, snippets, tunnels and actions, or
  type `user@host:port`. Open a result in a split.
- **Sync (beta)**: your hosts, snippets, tunnels and layouts on every computer, end-to-end encrypted
  (see [Sync](#sync-beta)). Off until you sign in.
- **Teams (beta)**: share vaults of hosts, snippets and tunnels with the people you work with, end-to-end
  encrypted (see [Teams](#teams-beta)). Everyone keeps their own login names and passwords.
- **Open several hosts at once**: in Ctrl+K or on Home, click hosts to select them (Tab in Ctrl+K,
  Shift+click for a range on Home), then *Open in split* (Enter) puts them side by side in one tab, ready
  for broadcast typing, or *Open as tabs* (Shift+Enter) gives each its own tab. Double-click or Enter on
  one host connects to it alone. In the hosts list, Ctrl+click or Shift+click does the same.
- **Snippets**: saved commands, pasted into the terminal from Ctrl+K. They never run until
  you press Enter.
- **Tunnels**: local port forwards and SOCKS proxies through a saved host, listening on
  127.0.0.1 only. Password-only hosts can share an open terminal's connection.
- **Tabs and split view**: up to eight panes per tab. Split any pane right or down, drag each
  divider on its own, and drag a pane by its header onto another to swap them. Merge tabs into
  a split, move a pane out to its own tab, maximize a pane, or lock one read only from its
  header. Right-click menus show each action's keys. Open tabs are listed in the
  left panel above your hosts (or shrink to a strip of icons when it's hidden); drag to
  reorder them. Prefer the classic strip? Preferences → General → Open tabs. Right-click a
  tab to duplicate, reconnect or rename it, or to edit its saved host while it's open.
- **Saved layouts**: save a set of tabs with their split panes (right-click a tab → Save tab
  as layout, or Home → Layouts) and open them all again in one click, from Home or Ctrl+K.
  One layout can open at startup. A layout keeps which hosts are open and how they're split,
  never anything typed in them.
- **Organize your hosts**: drag groups and hosts to put them in your own order, or into
  another group. The same with the keyboard (Alt+↑/↓) and from the right-click menu.
  Make an empty group with the folder button next to New host; rename or delete a group
  from its right-click menu (a deleted group's hosts stay, ungrouped).
- **Serial consoles**: connect to the console port of a switch, router or board over a USB or
  RS-232 cable, in a normal tab with recording, snippets and a *Send break* button. Pasted text is sent
  line by line, with a pause your device can keep up with.
- **Remote desktops (RDP)**: connect to Windows machines like any other host. Open them in
  their own window (FreeRDP 3, on Windows its own Remote Desktop Connection: shared folders, copy and paste of text and files, sound and
  microphone, printers, smart cards, USB devices (beta), one program only (RemoteApp), quality
  presets, RD Gateway, multiple monitors) or inside a TuxShell tab (built in: copy and
  paste of text and files, resizes with the tab). Certificates are pinned and you're warned if
  one changes. RDP hosts can go through an SSH jump host, and Remmina connections and Windows
  `.rdp` files import with their settings.
- **Terminal profiles**: per-host colours, background image, pane header colour, scrolling
  and bell options, and a command to run on connect.
- **History and recording**: Home → History lists your connections (never commands or
  output). Optionally record a session's screen output and play it back inside TuxShell.
- **1Password**: sign in with an `op://Vault/Item/field` reference instead of a stored
  password, and optionally use the SSH keys in the 1Password SSH agent (see below).
- **KeePassXC**: sign in with a `keepassxc:ssh://user@host` reference; the password stays in your
  KeePassXC database (see below).
- **Saved passwords**: optional, kept only in your system keyring (see below).
- **Broadcast typing** (Ctrl+Shift+B): type into all panes of a tab at once, leaving
  out any pane you choose.
- **Shared connections**: new panes, splits and the file browser reuse an open SSH
  connection, so you log in once.
- **File browser** (Ctrl+Shift+E): browse the focused pane's host, download, upload with a
  file picker or drag-and-drop. Rename, create folders, delete and change permissions, or
  edit a file in your desktop editor and upload it back. Never overwrites files on either
  side unasked.
- **Copy between servers**: in the file browser, Copy files or folders on one server, open
  another server's files and click *Paste here*. TuxShell streams them through its two open
  connections: nothing is saved on your computer, and the servers never need to reach or log
  in to each other. Also copies between your computer and a server.
- **SSH key generator** (*New SSH key* on Home, Preferences → Security, or *Generate…* next to a host's key file):
  makes Ed25519, RSA 4096, security-key (FIDO) or **post-quantum** ML-DSA-44 + Ed25519 keys
  with your system `ssh-keygen`, in `~/.ssh`. Never overwrites a key; the passphrase is typed
  into ssh-keygen directly and never stored. Post-quantum keys need OpenSSH with ML-DSA support
  on both your computer and the server, so the option appears only when yours has it.
  *Add to server…* puts a public key into a server's `authorized_keys` over the terminal you
  have open there, and *Test login* checks that the server accepts it.
- **Import and export**: import from `~/.ssh/config` (usernames optional), CSV/TSV, Excel
  (.xlsx), MobaXterm, Remmina, Remote Desktop (.rdp) files, PuTTY (SSH and serial sessions; Linux or a
  Windows .reg export) and Ansible INI
  inventories, with a preview of every host before it's saved. A ready-to-fill CSV template
  is included. Export as TuxShell JSON, CSV or ssh_config (Preferences → Hosts). Exports never
  contain passwords; imported passwords are kept only if you allow saving passwords.
  Remmina passwords come along too (from Remmina's keyring entry or its own file), and
  importing again can add passwords to hosts you already saved without changing them.
  Home reminds you of `~/.ssh/config` hosts you haven't saved; its × hides the reminder until
  new ones appear.
- **Clipboard history** (Ctrl+Shift+H): encrypted at rest with a key in your keyring.
  Skips password- and token-looking text. Pin and edit clips, choose how long they're kept.
  Each clip shows which host it was copied from.
- **Copy from the server**: copying in Claude Code, vim or tmux over SSH reaches your clipboard
  (OSC 52). Programs on the server can only copy, never read your clipboard. Two guards are on by
  default: only the pane you're using can copy, and pasting text a server copied asks first and
  names the server. All three options are in Preferences → General → *Copy from the server*.
- **Preferences** (Ctrl+,): font (bundled or any installed monospace font), size, spacing,
  weights, cursor, colour schemes (Solarized, Dracula, Nord, Gruvbox, One Dark, Tango…),
  scrollback, copy on select, right-click paste, bell, local shell, how the window opens
  (as you left it, maximized or full screen) and always on top (not on Wayland). Saved to
  `~/.config/tuxshell/settings.json` (macOS and Windows: see [Where your data lives](#where-your-data-lives)).
- **Terminal menu** (right-click): copy, paste, set title, split, open in new tab, read
  only, scrollbar, zoom, each with its keys. Ctrl+mouse wheel zooms text. Pasting text with
  line breaks shows it first and asks (Preferences → General → *Ask before pasting several
  lines*), so a paste can't run commands you didn't mean to.
- **Command marks**: every command you run is marked on the scrollbar; click a mark or press Ctrl+Up /
  Ctrl+Down to get back to the start of a long output. Nothing is installed on the server.
- **Themes**: TuxShell Dark and Light plus Dark Modern and Light Modern (VS Code colours), Dracula, Nord, One Dark,
  Gruvbox, Solarized, Catppuccin, Tokyo Night and GitHub; pick a dark and a light one, follow the system,
  choose your own accent colour, or import any VS Code colour theme from its .json file.
- **About and updates** (Preferences → About): the version and project links. Check for
  updates on request and at startup (on by default; turn it off in Preferences → About). TuxShell only
  links to the new release; it never downloads or installs anything itself.

All shortcuts are listed in Preferences → Shortcuts, where you can change them or turn them off
(click Change and press the new keys; Esc cancels). Any key or combo works. If the terminal or
the system needs it (Ctrl+C, a key on its own, ⌘Q or ⌘Space on macOS), you're warned first and
can still use it. Shortcuts with Ctrl, Alt, ⌘ or an F key leave normal typing alone; in text
fields a key without them still types. On macOS the app's shortcuts use ⌘ where this page
says Ctrl (Ctrl+Shift+L becomes ⇧⌘L), and the terminal copies and pastes with ⌘C and ⌘V, so Ctrl
stays with the programs in the terminal.

## Install

Download TuxShell from the [releases page](https://github.com/vgrigolaia/tuxshell/releases), or on Linux
install it from its package repository.

### Linux

Add the TuxShell package repository once, and your system updates TuxShell along with
everything else (`sudo apt upgrade`, `sudo dnf upgrade`):

```sh
# Debian, Ubuntu (a fresh install may not have curl)
sudo apt install -y curl
sudo install -d -m 0755 /etc/apt/keyrings
sudo curl -fsSLo /etc/apt/keyrings/tuxshell.asc https://pkg.tuxshell.io/tuxshell.asc
echo "deb [signed-by=/etc/apt/keyrings/tuxshell.asc] https://pkg.tuxshell.io/apt stable main" \
  | sudo tee /etc/apt/sources.list.d/tuxshell.list
sudo apt update && sudo apt install tuxshell

# Fedora, RHEL, AlmaLinux, Rocky Linux
sudo curl -fsSLo /etc/yum.repos.d/tuxshell.repo https://pkg.tuxshell.io/rpm/tuxshell.repo
sudo dnf install tuxshell
```

The packages and the repository are signed; dnf asks you once to accept the key. Its fingerprint
is `A82A 6FBD 31D2 861C 5A22  0E33 D390 FC47 AB2E B455`.

Or download a package from the releases page and install it:

```sh
# Fedora, RHEL, AlmaLinux, Rocky Linux
sudo dnf install ./tuxshell-1.13.2-1.x86_64.rpm

# Debian, Ubuntu
sudo apt install ./tuxshell_1.13.2-1_amd64.deb
```

Or run the AppImage on any distribution:

```sh
chmod +x TuxShell-1.13.2-x86_64.AppImage
./TuxShell-1.13.2-x86_64.AppImage
```

Or install the Flatpak on any distribution with [Flatpak and Flathub set up](https://flathub.org/setup).
The GNOME runtime it needs is installed from Flathub along with it:

```sh
flatpak install --user TuxShell-1.13.2-x86_64.flatpak
flatpak run io.github.vgrigolaia.TuxShell
```

In the Flatpak, ssh runs inside the sandbox; local shell tabs, the 1Password CLI and FreeRDP run
on your system. Its data is kept in `~/.var/app/io.github.vgrigolaia.TuxShell/`, so export your
hosts from another TuxShell (Preferences → Hosts) and import them there. Updates: install the
next release's `.flatpak` the same way.

Supported: Fedora 39+, RHEL/Alma/Rocky 10, Debian 13+ and Ubuntu 24.04+. TuxShell needs
GTK 4 and WebKitGTK 6.0. Remote hosts need GNU `find` for the file browser, and `tar` to copy between servers.

Serial consoles on Linux need permission to use serial ports. On Fedora, Debian and Ubuntu, run
`sudo usermod -aG dialout $USER` once, then log out and back in.

Remote desktops in their own window use FreeRDP 3 (`freerdp` on Fedora, `freerdp3-x11` on
Debian and Ubuntu), which the packages recommend and install where available. Remote desktops
in a tab need nothing extra.

### macOS (beta)

Download `TuxShell-<version>-universal.dmg` (Apple silicon and Intel, macOS 12 or newer), open
it and drag TuxShell to Applications. Its checksum is in the `.sha256` file next to it
(`shasum -a 256 -c TuxShell-<version>-universal.dmg.sha256`).

The app isn't notarized by Apple yet, so the first start is blocked. Open it once, then go to
System Settings → Privacy & Security and click **Open Anyway**. Or, in Terminal:

```sh
xattr -dr com.apple.quarantine /Applications/TuxShell.app
```

TuxShell uses the `ssh` that comes with macOS. Optional, with [Homebrew](https://brew.sh):
`brew install freerdp` for remote desktops in their own window, and the 1Password CLI for
1Password references. Remote desktops in a tab need nothing extra.

To use ⌘Space in TuxShell, first give Spotlight another shortcut in System Settings → Keyboard →
Keyboard Shortcuts.

macOS support is new, so please [report](https://github.com/vgrigolaia/TuxShell/issues) anything
that doesn't work. Test builds (versions like `1.6.1-beta.1`) appear on the releases page as
pre-releases, with only the `.dmg`; the update check never offers them.

### Windows (beta)

You need 64-bit Windows 11, or Windows 10 version 1809 or newer.

1. Download `TuxShell-<version>-windows-x64-setup.exe` from the releases page and run it. Choose
   *Install for all users* (in `C:\Program Files`, needs an administrator) or *Install for me only* (no administrator
   needed). Updates go where TuxShell already is; to move it, uninstall it first, which keeps your hosts. To deploy it
   silently, run the installer with `/VERYSILENT /ALLUSERS`.
2. The file isn't signed yet, so Windows may say that it protected your PC. Check that you downloaded it from this
   repository's releases page, then click **More info → Run anyway**. To compare its checksum with the one in
   `SHA256SUMS`, run this in PowerShell:

```powershell
Get-FileHash .\TuxShell-<version>-windows-x64-setup.exe
```

TuxShell uses the `ssh` that comes with Windows. If it's missing, add **OpenSSH Client** in Settings → System →
Optional features (on Windows 10: Settings → Apps → Optional features). It also needs Microsoft's WebView2 Runtime, which Windows 11 has; if yours doesn't, the installer
opens the page to get it.

To update, run the new version's installer. It closes TuxShell first, which ends your open sessions. Your hosts and
settings stay, also when you uninstall TuxShell in Settings → Apps.

#### TuxShell on Windows

Windows' `ssh` can't share one connection between tabs and tools, so some things differ from Linux and macOS:

- **Each tab, tunnel and the file browser logs in for itself.** Keys, an ssh agent, saved passwords, 1Password and
  KeePassXC answer without asking again. For a host without any of those, the file browser has a **Log in…** button.
- **Tunnels** to a host that takes only a password need it saved, or in 1Password or KeePassXC.
- **Jump hosts** in the file browser, tunnels, remote desktops and a key's *Test login* have to accept a key or agent.
  In a terminal tab they can ask for a password as usual.
- **Copying folders** to or from your computer leaves out symbolic links, and lists them.
- **Remote desktops in their own window** use Windows' Remote Desktop Connection. It shares whole drives, not single
  folders, has no USB devices, and asks what to share each time you connect.
- **Local tabs** open PowerShell; choose another shell in Preferences.

Windows support is new, so please [report](https://github.com/vgrigolaia/TuxShell/issues) anything that doesn't work.

## Jump hosts

To reach a server through another one (a bastion), open the server in the host editor and pick
the **Jump host**: click the field and type part of a saved host's name or address to find it.
Any saved SSH host can be a jump host. TuxShell uses that host's address, user and port, plus
its own jump host if it has one. **Test** checks the login through the jump host before you save.

Choose **Other** to type an address or a `~/.ssh/config` name instead (`user@host:port`;
separate several hops with commas). Jump hosts configured in `~/.ssh/config` keep working too.

The jump host signs in with your keys or SSH agent (for example the 1Password agent); its
saved key file and password aren't used for the hop, and a password it asks for is typed in the
terminal.
If the jump host login fails, or the jump host can't reach the server, the tab shows the jump
host's own error under *Jump host:*.

## Sync (beta)

*Sync & Teams* in the sidebar keeps your hosts, snippets, tunnels, saved layouts and the order of your host
groups the same on every computer you sign in on. It's free for your own computers and off until you sign in.

- **End-to-end encrypted.** Everything is encrypted on your computer before it leaves, with keys made from your
  password and a 256-bit Secret Key that only you have. The sync service (sync.tuxshell.io, on Cloudflare,
  with the data kept in the EU) stores only encrypted data and can't read your hosts, not even their names.
- **Your look comes along:** the theme, accent colour, imported themes, fonts, terminal profiles and shortcuts (Linux
  and Windows share theirs, macOS keeps its own). Turn off *Sync preferences* on the page to keep a computer's own.
- **What stays on this computer:** saved passwords, SSH keys, connection history, recordings, the clipboard
  history, background images and settings such as the window, app lock and saving passwords. 1Password and KeePassXC references sync; the passwords they point to don't.
- **Your Secret Key** is in the *Emergency Kit* you save when you create the account. You need it, with your
  password, to sign in on another computer. Keep it somewhere safe: if you lose both the kit and every signed-in
  computer, nobody can recover the synced copy, because nobody else has the key.
- **Forgot your password?** A computer that is still signed in can set a new one: *Change password… → Forgot your
  password?* emails you a code. Nobody can do that for you if no computer is signed in.
- **Automatic.** Changes go out a few seconds after you make them and every few minutes otherwise. It works
  offline and catches up later. If a sync would delete more than half of something (for example most of your
  hosts), TuxShell asks first.
- **Your account:** change the password or delete the account (and everything stored with it) on the same page.
  Besides the encrypted data, the service keeps your email address, when the account was made and how many
  items it holds. It doesn't store your password, your Secret Key or your IP address.

## Teams (beta)

With a Sync account you can create a team on the *Sync & Teams* page and share vaults of hosts, snippets and tunnels.

- **End-to-end encrypted**, like Sync: the service can't read what's in a vault. It does see the team's name, who its
  members are, their roles, which vaults they can open and the email address each of them uses in the team.
- **Invite with a one-time code**, then compare a safety code with the person before you let them in. For each vault
  you choose who can connect and who can also edit.
- **Your logins stay yours.** Each person uses their own login name, password, key and password manager reference for
  a team host; those never leave the computer. If a teammate changes where a host connects, TuxShell asks before it
  uses them again.
- **Leaving.** When someone is removed or loses access, the vaults they could open get a new key, and TuxShell drops
  the team's hosts from their computer at the next sync. They may have kept a copy of what they could already see, so
  also remove their access on the servers.
- **Share a host or a whole group** from its right-click menu (*Share with team…*). The team gets its own copy, and
  teammates see a message about the new hosts. A vault on the team's card lists what is in it and who shared it.
- **Activity.** The team's card shows who added, changed or deleted shared hosts, snippets and tunnels in the last 90
  days, and who joined, left or got another role. It's encrypted too, and never records connections, commands or passwords.
- **Handing a team over.** The owner offers it to an admin, who has 7 days to accept or decline.
- **Several companies.** One account can be in several teams at once. Each company gives you its own code: use *Join
  with a code* once for each. Add your work emails under *Account* so a company can invite you at its own address; it
  sees only that address, not your other teams. Every vault shows its team's name, so you can tell them apart.

What the service stores is in the [privacy policy](https://tuxshell.io/privacy).

## Where your data lives

| What | Where |
|---|---|
| Hosts | `~/.local/share/tuxshell/hosts.db` |
| Team hosts (if you are in a team) | `~/.local/share/tuxshell/teams.db` |
| Clipboard history (encrypted) | `~/.local/share/tuxshell/clipboard.db` |
| Clipboard key | your system keyring, as "TuxShell" |
| Preferences | `~/.config/tuxshell/settings.json` |
| App lock (if on: options and the password's hash) | `~/.config/tuxshell/applock.json` |
| Sync state (if you sign in: what was synced, no secrets) | `~/.local/share/tuxshell/sync.db` |
| Sync sign-in keys (if you sign in) | your system keyring, as "TuxShell" |
| Terminal background images | `~/.local/share/tuxshell/backgrounds/` |
| Session recordings (only if you record) | `~/.local/share/tuxshell/recordings/` |

On macOS the files are in `~/Library/Application Support/TuxShell/` and the system keyring is
the macOS Keychain. On Windows they are in `%LOCALAPPDATA%\TuxShell\` and the system keyring is
Windows Credential Manager.

Saved passwords, if you allow them, are in your desktop keyring too (see below). TuxShell
never writes passwords to its own files.

## Passwords and security

TuxShell can log you in three ways (Preferences → Security):

- **SSH keys or your ssh agent** (recommended): nothing secret is stored by TuxShell.
- **1Password**: a host stores only an `op://Vault/Item/field` reference; the password stays in
  your vault and is read when you connect (see below).
- **KeePassXC**: a host stores only a `keepassxc:ssh://user@host` reference; the password is read
  from the open KeePassXC when you connect (see below).
- **Saved passwords**, for servers that only accept passwords. *Allow saving passwords* is on by
  default (turn it off in Preferences → Security). A password is saved when you type it into a
  host, tick *Remember* at a password prompt, or import a file that contains it. Passwords are
  stored encrypted in your system keyring (GNOME Keyring or KWallet on Linux, the Keychain on
  macOS, Credential Manager on Windows) and unlocked when you log in. Anyone using your logged-in session can use them.

If a server's key changes (after a reinstall, or because someone is in the middle of the
connection), ssh refuses to connect. The tab then explains what happened, shows the new key's
fingerprint and offers *Remove old key and reconnect*. That removes only this host's (or its jump
host's) old entry from your `known_hosts`, and ssh then shows the new key in the terminal and asks
you to accept it. If you don't know why the key changed, ask the server's admin first.

When ssh asks for a password, TuxShell answers through ssh's own `SSH_ASKPASS` mechanism over a
private socket, so the password never appears in ssh's command line, its environment or the
terminal. Only the host's own ssh gets its password: prompts from jump hosts, host key questions
and key passphrases are shown in the terminal as usual. The order is: the 1Password or KeePassXC
reference, then the saved password, then a password box. Each is tried once; if it's refused, TuxShell asks
you instead and says why.

### App lock

TuxShell offers the app lock when it starts for the first time; you can skip it and turn it on later in
Preferences → Security → *App lock*. It hides TuxShell behind a password of its own:
when it opens (every time, the first time after you log in to the computer, or never), after a while
without use, when the screen locks or the computer sleeps, or with the lock button in the title bar.
Open sessions and tunnels keep running while it's locked; TuxShell refuses to open connections or show
saved passwords and the clipboard history until it's unlocked. Changing its options or turning it off
needs the password.

It can also open with the computer's own login, if you turn that on: on Linux your password (or a
fingerprint, where your login takes one) in the desktop's authentication dialog, with the .deb and .rpm
packages (not the Flatpak or AppImage); on macOS Touch ID or the Mac's password; on Windows, Windows Hello
(PIN, face or fingerprint), if you have set it up. You choose which one is
the default: the computer's login opens by itself when TuxShell locks, or the lock password stays first.
Anyone who knows your computer's password or PIN can then open TuxShell.

It keeps out someone at your unlocked computer. It doesn't encrypt your hosts: anyone who can read your
files can see them, and can turn the lock off by deleting `applock.json` next to `settings.json`. The
password itself is never stored, only an Argon2id hash. There is no other way to reset it.

### SSH keys (including post-quantum)

No key yet? Click **New SSH key** on the Home page (also in Preferences → Security → *SSH keys*, and
*Generate…* next to a host's *Key file*).

1. Pick a type. **Ed25519** is recommended and works with every current server. **Post-quantum hybrid
   (ML-DSA-44 + Ed25519)** appears when your OpenSSH can make it; **RSA 4096** is for old servers;
   **Security key** keeps the key on a FIDO hardware key.
2. Give it a file name in `~/.ssh` and a passphrase (recommended), then click **Generate**. TuxShell runs
   your system `ssh-keygen`; the passphrase is typed into it directly and never stored. An existing key is
   never overwritten.
3. Click **Add to server…**, choose a server you have a terminal open to and click **Add key**. The public
   key is added to that server's `~/.ssh/authorized_keys` over your open connection, so this works on
   servers you log in to with a password, and never adds the same key twice.
4. Click **Test login**. A separate connection offers only this key and tells you whether the server accepts
   it (a key with a passphrase is checked without it). Through a jump host it goes over your open tab, so
   the jump host isn't asked again.
5. Put the key in the host's **Key file** (the form's *Generate…* fills it in for you).

When both your computer and the server run OpenSSH 9.0 or newer, the connection already uses a post-quantum
key exchange by default, whatever key you use (ML-KEM since OpenSSH 10, sntrup761 before); older servers, such
as the OpenSSH 8 in RHEL 8, don't offer one. This comes from OpenSSH, not from TuxShell. A
post-quantum key also protects the login itself, but only servers with a recent OpenSSH accept it: *Test
login* tells you when a server doesn't (for example "OpenSSH_9.9 doesn't accept ssh-mldsa44-ed25519
keys"), so keep an Ed25519 key too. TuxShell enables the post-quantum key type for the hosts that use one;
to use it outside TuxShell add `PubkeyAcceptedAlgorithms +ssh-mldsa44-ed25519` to `~/.ssh/config`.

### 1Password

1. Install the 1Password app and the [1Password CLI](https://developer.1password.com/docs/cli/get-started/)
   (`op`), on Linux from 1Password's own repository.
2. In the 1Password app, turn on Settings → Developer → **Integrate with 1Password CLI**.
3. In 1Password, use **Copy Secret Reference** on the password field, and paste it into the host's
   *Password reference* (for example `op://Infra/db-01/password`). **Check** confirms it works.

When the server asks for the password, TuxShell runs `op read` and passes the answer through the
same private channel as saved passwords. 1Password may ask you to approve. The value is never
stored, logged or shown, and the reference works even with *Allow saving passwords* off. If it's
refused, TuxShell asks you instead. Remote desktops use it in their own window; in a tab you type
the password.

To use the SSH keys kept in 1Password, turn on 1Password's SSH agent (Settings → Developer) and
*Use the 1Password SSH agent* in Preferences → Security (off by default). TuxShell's ssh then uses
the agent (`~/.1password/agent.sock` on Linux,
`~/Library/Group Containers/2BUA8C4S2C.com.1password/t/agent.sock` on macOS), through jump hosts
too. Hosts that pick an agent in `~/.ssh/config` (`IdentityAgent`, including `SSH_AUTH_SOCK`)
keep it, so if your config already sends hosts to 1Password you can leave this off. On Windows
there is no such setting: turn on the agent in 1Password, and Windows' ssh finds it by itself.

### KeePassXC

TuxShell asks the running KeePassXC for passwords the way its browser extension does; it never
sees your database or its master password.

1. In KeePassXC, turn on Settings → Browser Integration → **Enable browser integration** (no
   browser or extension is needed).
2. In TuxShell, open Preferences → Security → KeePassXC and press **Connect to KeePassXC**.
   KeePassXC asks whether to allow TuxShell and what to call it. That permission is kept in your
   system keyring.
3. In a host's settings, press **Use KeePassXC for this host**. That fills in a reference such as
   `keepassxc:ssh://root@db01.example`. Give the KeePassXC entry the URL after `keepassxc:`
   without the user (`ssh://db01.example`, with `:port` if it isn't 22) and the same username.
   **Check** confirms it works.

When the server asks for the password, KeePassXC must be open; if it's locked it asks you to
unlock it, and it may ask you to allow access to the entry (it can remember that). If several
entries share the URL, the username in the reference picks one. Like 1Password, the password is
never stored, logged or shown, and remote desktops use it in their own window. In the Flatpak,
TuxShell can reach KeePassXC through `$XDG_RUNTIME_DIR/app/org.keepassxc.KeePassXC`.

For SSH keys kept in KeePassXC, turn on its SSH agent (KeePassXC → Settings → SSH Agent); TuxShell's
ssh uses it through your usual `SSH_AUTH_SOCK`. On Windows, choose OpenSSH (not Pageant) there.

## Build from source

Requirements: Go 1.27+, Node.js 22+, [Task](https://taskfile.dev) and the Wails v3 CLI
(`go install github.com/wailsapp/wails/v3/cmd/wails3@v3.0.0-beta.28`).

System packages:

```sh
# Fedora
sudo dnf install gcc pkgconf-pkg-config gtk4-devel webkitgtk6.0-devel

# Debian 13+ / Ubuntu 24.04+
sudo apt install build-essential pkg-config libgtk-4-dev libwebkitgtk-6.0-dev
```

Then:

```sh
task dev       # run with live reload
task build     # build bin/tuxshell
task package   # build .rpm, .deb and AppImage into bin/
task tools     # once: golangci-lint, gitleaks and govulncheck for task lint
task lint      # golangci-lint, gitleaks secret scan, govulncheck, svelte-check
task test      # Go and frontend (Vitest) tests
```

If the window stays blank on Wayland, try `WEBKIT_DISABLE_DMABUF_RENDERER=1 task dev`.

On macOS you need the Xcode Command Line Tools (`xcode-select --install`) instead of the GTK
packages. `task dev` works the same, and `task darwin:package:universal` builds `bin/tuxshell.app`
for Apple silicon and Intel. The release `.dmg` is built by the
[macOS workflow](.github/workflows/macos.yml) on GitHub Actions, which also runs the tests on
macOS for every release tag and adds the `.dmg` to that release. A `vX.Y.Z-beta.N` tag does the
same as a pre-release, which the package repository skips.

On Windows, Go, Node.js and the Wails CLI are enough; no C compiler is needed. The
[Windows workflow](.github/workflows/windows.yml) shows each step: it builds `bin/TuxShell.exe`, runs the Go tests,
and makes and tests the installer with [Inno Setup 6](https://jrsoftware.org/isinfo.php).

## Contributing

Bug reports and pull requests are welcome. See [CONTRIBUTING.md](CONTRIBUTING.md); pull
requests need a one-time [Contributor License Agreement](CLA.md).

## License

TuxShell is free software under the [GNU General Public License v3.0 or later](LICENSE).

Operating system logos are from [Simple Icons](https://simpleicons.org) (CC0 1.0). They are
trademarks of their owners and are used only to identify each system. The TuxShell name and
logo are covered by [TRADEMARKS.md](TRADEMARKS.md).
