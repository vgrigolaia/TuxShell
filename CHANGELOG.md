# Changelog

All notable changes to TuxShell are listed here. Versions follow
[Semantic Versioning](https://semver.org).

## [Unreleased]

## [1.13.2] - 2026-12-30

### Added

- Serial consoles: a pause after each pasted line, because many switches lose text that arrives too fast. New hosts wait
  50 ms, hosts you already have send without one, as before; change it in the host's settings. Ctrl+C stops a paste.
- Teams: *Activity* on the team's page shows who added, changed or deleted shared hosts, snippets and tunnels in the last
  90 days, and who joined, left or got another role. It is encrypted like the hosts, and it never records connections,
  commands or passwords. Everyone in the team needs this version for their changes to show.
- Teams: handing a team over needs the new owner's consent. The owner offers it, the admin has 7 days to accept or decline,
  and either side can still change their mind. Both need this version; an older one can't hand a team over any more.
- Importing from PuTTY includes serial sessions, with their port, speed, data bits, parity and stop bits. Flow control isn't
  imported, because TuxShell doesn't have it.

## [1.13.1] - 2026-12-30

### Added

- A new install offers the app lock when TuxShell starts for the first time. Skip it if you don't need it; it stays in
  Preferences → Security.
- Serial consoles: connect to the console port of a switch, router or board over a USB or RS-232 cable. Choose *Serial* in
  a new host and set the port and speed (9600 8N1 to begin with). It opens in a normal tab, with splits, themes, snippets
  and recording, and a *Send break* button. On Linux your user must be allowed to use serial ports; TuxShell shows the
  command when it isn't.

### Changed

- Windows: the installer now asks whether to install for all users, in Program Files, or only for you, which needs no
  administrator. Updates stay where TuxShell already is.
- The Flatpak can now open this computer's devices, which serial ports need.

### Fixed

- Linux: TuxShell could crash while quitting, or when the desktop's message bus restarted.
- Copying between servers says why it failed, for example "No space left on device", instead of "signal: killed" or
  "context canceled".

## [1.13.0] - 2026-12-29

### Added

- Windows (beta): TuxShell runs on 64-bit Windows 10 (1809 or newer) and Windows 11, with an installer that needs no
  administrator. It uses the ssh that comes with Windows. What differs from Linux and macOS is in the README, under
  *TuxShell on Windows*.
- Sync: the theme, accent colour, imported themes, fonts, terminal profiles and shortcuts now sync too, so a new computer
  looks like your other ones after you sign in. Linux and Windows share their shortcuts, macOS keeps its own. If two computers already
  look different, both take the look that synced first; no terminal profile is lost. Turn off *Sync preferences* on the *Sync
  & Teams* page to keep a computer's own look.

### Changed

- A link whose text hides its address shows the address first and opens in your browser when you agree.
- Sync saves its bookkeeping in batches, so syncing many hosts is faster.

### Fixed

- The two lists in the app lock's options no longer overlap.
- *Test login* for a key no longer takes the answer of a jump host set in `~/.ssh/config` for the server's.

## [1.12.1] - 2026-12-28

### Added

- Sync: set a new password when you forgot the old one, on a computer that is still signed in (*Sync & Teams → Change
  password… → Forgot your password?*). A code emailed to you confirms it; hosts, teams and the Emergency Kit stay the same.
- Teams: share a whole group from its right-click menu, on Home too, or several groups and hosts at once with *Select
  hosts* in the hosts panel. Hosts that can't be shared, such as ones the team already has, are left out and listed.
- Teams: a message says when teammates shared new hosts, with *Show*; the vault shows how many are new until you looked.
- Teams: *New group* can make the group in a team vault, and each group of a vault has its own + for a new host.
- Teams: click a vault on the team's card to see its hosts, who shared them, and only the ones you shared.
- Sync shows how many records went up or down and how many are left, also per team vault.

### Changed

- Signing out of Sync says what you need to sign in again, and offers a new password first.
- Teams: *Copy to vault* and *Move to vault* are now *Share with team* and *Move to team*, and the window says that the
  team gets its own copy.
- Home shows the hosts of a team vault under their groups.
- Host counts say how many are yours and how many your teams', such as *165 + 12 team*.
- Dropdowns look the same everywhere, instead of the grey system ones.
- Coming back to the TuxShell window syncs right away, at most once a minute.

## [1.12.0] - 2026-12-28

### Added

- Teams (beta, *Sync & Teams*): shared vaults of hosts, snippets and tunnels, end-to-end encrypted. Invite people
  with a one-time code, compare a safety code before letting them in, and choose per vault who can connect and who
  can edit. Copy or move your own hosts to a vault from their right-click menu.
- Each person keeps their own login name, password, key and password manager reference for a team host; they never
  leave the computer. If a teammate changes where a host connects, TuxShell asks before it uses them again.
- Removing someone from a team, or taking away access, gives the vaults they could open a new key, and their computers
  drop the team's hosts at the next sync. Members can leave, and the owner can hand the team over or delete it.
- One account can be in the teams of several companies at once; each team sees only its own members and vaults.
- Add your work emails to your account (*Sync & Teams → Account*), so each company can invite you at its own address.
  Its team sees only that address, and you still sign in with your own.

### Fixed

- Pasted text and snippets no longer pass control characters to the terminal. Hidden ones could run a command before
  you pressed Enter.
- Closing the last tab of a host no longer ends the sessions of another saved host with the same address.
- Opening a split view no longer makes its terminals compete for the graphics card, which could stall the window
  for a moment.

## [1.11.0] - 2026-12-26

### Added

- Sync (beta, *Sync & Teams* in the sidebar): hosts, snippets, tunnels, saved layouts and the host group order
  on every computer you sign in on, end-to-end encrypted with your password and a Secret Key from your
  Emergency Kit. Saved passwords, SSH keys, history and the clipboard never leave the computer. Free for your
  own computers; off until you sign in. Accounts can change their password or be deleted from the same page.
  Each computer signs the synced data after it changes it, so sync stops if the server serves an older copy or
  leaves records out.
- App lock: unlock with the computer's own login if you turn it on (Linux: your password or fingerprint through
  polkit, .deb and .rpm only; macOS: Touch ID or the Mac's password), and choose it or the lock password as the
  default way to unlock.

### Changed

- App lock on macOS also locks when the screen locks, the Mac sleeps or you switch users.

## [1.10.0] - 2026-12-25

### Added

- App lock (Preferences → Security, off by default): a password that hides TuxShell when it opens (every time,
  the first time after login, or never), after a while without use, when the screen locks or the computer sleeps
  (Linux), or with the lock button and shortcut. Sessions keep running; connections, saved passwords and the
  clipboard history stay closed until it's unlocked.

## [1.9.1] - 2026-12-24

### Changed

- Remote desktops in a TuxShell tab are no longer marked beta. USB devices in the own-window mode and the
  macOS version stay beta.

## [1.9.0] - 2026-12-18

### Added

- Open several hosts at once: in Ctrl+K and on Home, a click selects a host (Tab in Ctrl+K, Shift+click for
  a range on Home). *Open in split* (Enter) puts them side by side in one tab, *Open as tabs* (Shift+Enter)
  opens each in its own tab. Double-click or Enter connects to one host as before. The hosts list gets an
  *As tabs* button next to *Open in tiles*.
- *Report a problem* (Preferences → About) opens a GitHub bug form with your TuxShell version, system, install
  type and OpenSSH version already filled in. *Copy diagnostics* includes them too. Nothing is sent by itself.
- App themes (Preferences → Appearance): Dark Modern and Light Modern (VS Code colours), Dracula, Nord,
  One Dark, Gruvbox Dark, Solarized Dark and Light, Catppuccin Mocha and Latte, Tokyo Night, GitHub Dark and
  Light. Pick one dark and one light theme; *Follow system* switches between them. Terminals set to *Match app
  theme* take the theme's terminal colours. An accent colour of your choice can replace the theme's.
- Import a VS Code colour theme (Preferences → Appearance → *Import a VS Code theme…*): pick its .json file
  (installed themes are in ~/.vscode/extensions/…/themes/) and it becomes an app theme with its own terminal
  colours. Only the colours are read; text is adjusted where needed so it stays readable.
- Command marks: each command you run gets a red mark on the scrollbar (hover shows the command, click goes
  there and lights its line up). Ctrl+Up / Ctrl+Down (or the terminal menu) scroll to the previous or next
  command, e.g. back to the start of a long log. Enter on an empty prompt marks nothing. Works on any server, nothing is installed there; shells
  that report their prompts (OSC 133) are marked by the prompt. Full-screen programs such as vim and less keep
  Ctrl+Up/Down. Preferences → General → *Mark commands on the scrollbar* (on by default).

### Fixed

- Preferences → Security → SSH keys says exactly when connections already use post-quantum key exchange
  (OpenSSH 9.0 or newer on both ends).

## [1.8.2] - 2026-12-10

### Added

- Copy files and folders between two servers from the Files panel: *Copy* (right-click or Ctrl+C) on one
  server, then *Paste here* in another server's Files panel, with progress and Cancel. The data streams
  through TuxShell's two open connections, so nothing is saved on your computer and the servers don't need
  to reach each other. An existing name is never overwritten unasked: the panel offers *Replace* (after a
  confirmation; the old item is deleted only once the new one has fully arrived). A cancelled or broken
  copy leaves nothing half-written. Works between your computer and a server too.
- SSH key generator (*New SSH key* on Home, Preferences → Security → *SSH keys*, and *Generate…* next to a host's key file):
  Ed25519 (recommended), RSA 4096, security key (FIDO) and, when your OpenSSH supports it, a
  post-quantum hybrid key (ML-DSA-44 + Ed25519). Keys are made by your system `ssh-keygen` in
  `~/.ssh`, never over an existing file; the passphrase is typed into ssh-keygen directly, never put on
  its command line or stored. The page lists your keys with fingerprints and copies a public key in one
  click, and explains that connections already use post-quantum key exchange.
- *Add to server…* for a key: puts its public key into `~/.ssh/authorized_keys` on a server you have a
  terminal open to (over that connection, so password logins work; never added twice), and *Test login*
  checks with a separate connection whether the server accepts the key, even one with a passphrase.
- Hosts whose key file is a post-quantum key get `PubkeyAcceptedAlgorithms +ssh-mldsa44-ed25519`, since
  OpenSSH (and Fedora's crypto policy) leaves that type out of ssh's default list and would skip the key.

### Fixed

- Background ssh commands (file browser, *Test*, the new key test) could freeze TuxShell when it was started
  from a terminal and a jump host asked for a key passphrase. They now run without a terminal and fail
  instead of asking.

## [1.8.1] - 2026-12-02

### Added

- Two guards for copy from the server, both on by default (Preferences → General → *Copy from the server*,
  with a short explanation of each option):
  - *Only from the pane you're using*: a server in another pane, tab or a background window can't change
    your clipboard.
  - *Ask before pasting what a server copied*: shows the text and which server copied it before it's
    pasted, even a single line.

### Fixed

- Hosts behind a jump host: the Files panel said "not connected" and closing the last tab didn't end the
  connection (since 1.8.0, with OpenSSH 9.6 or newer). The terminal's shared connection now uses the same
  socket as everything else.

## [1.8.0] - 2026-12-02

### Added

- Programs on the server can copy to your clipboard (OSC 52), so copying in Claude Code, vim or tmux over
  SSH works. They can only copy, never read your clipboard. Preferences → General →
  *Let programs on the server copy to your clipboard* (on by default).

### Fixed

- After typing a password in the password box, the terminal takes the keyboard back by itself; no
  click needed.
- When the login to a jump host fails, the tab now says why under *Jump host:* (for example
  "Permission denied" or a changed host key), instead of only "Connection closed by UNKNOWN port 65535".
- Moving between the panes of a split tab no longer makes the pane headers and terminals jump: a
  header now stays one line high in narrow panes.

## [1.7.0] - 2026-11-20

### Added

- *Edit host…* in a tab's right-click menu, for tabs opened from a saved host.
- Any key or combination can be a shortcut, including ⌘Space on macOS. Keys the terminal or the
  system needs only show a warning first.
- The host editor's Jump host field lists your saved SSH hosts. Type part of a name or address
  to find one, or choose *Other* to type an address.
- Pasting text with line breaks into a terminal asks first and shows the text (Preferences →
  General → *Ask before pasting several lines*).
- Split any pane right or down: a third pane goes exactly where you ask. Every divider resizes on its
  own, and dragging a pane by its header onto another one swaps them. Saved layouts keep the new
  splits; older layouts open as before.
- When a server's key has changed, the tab explains it and offers *Remove old key and reconnect*;
  ssh then shows the new key and asks you to accept it.
- A lock button in the pane header makes a pane read only (typing, pasting and multi-exec are ignored).
- Up to eight panes per tab (was four).
- Right-click menus show each action's keys. New default keys: Duplicate tab Ctrl+Shift+D, Reconnect
  Ctrl+Shift+F5, Rename tab Ctrl+Shift+F2, Split right / down with another host Ctrl+Shift+N / Ctrl+Shift+M
  (⌘ on macOS). All can be changed in Preferences → Shortcuts.

### Changed

- Hosts that stay unreachable are pinged every 5 minutes instead of every minute.
- A clearer warning when a shortcut is Shift plus a key you type with (Shift+Space, Shift+letter).

### Fixed

- A jump host that names a saved host now connects through that host's address, user and port
  (before, ssh got only the name and failed with "Could not resolve hostname"). This covers
  terminals, the file browser, tunnels and Test in the host editor.
- Dragging a divider or resizing the window no longer leaves cut-off copies of a long prompt in the
  terminal: the server hears one size when the drag ends, instead of one for every pause.

## [1.6.0] - 2026-11-12

### Added

- Favourite host groups: right-click a group in the sidebar or on Home and choose *Add to favourites*.
  Starred groups come first, and Home opens on a *Favourites* view with just their hosts.
- On Home: a *New group* button, drag host cards onto a group chip to move them, rename a group from
  its chip, and expand or collapse all groups (also in the sidebar).
- New shortcuts: *Split right* (Ctrl+Shift+R), *Next tab* / *Previous tab* (Ctrl+PageDown / Ctrl+PageUp),
  plus *Duplicate tab*, *Reconnect*, *Close tab* and *Split with another host* to set in
  Preferences → Shortcuts. Menus and buttons show their keys.
- Click a clip in the clipboard history to copy it; double-click pastes it into the terminal.
- Preferences → About → Diagnostics (folded): typing, tab switch and new tab times, and *Copy
  diagnostics* for bug reports.

### Changed

- Closing the last tab of a host now closes its ssh connection, and quitting TuxShell closes them all.
  Nothing stays connected in the background (a tunnel that uses the connection keeps it open).
- The Files panel stays with the host it was opened on: it hides on other hosts' tabs instead of
  logging in there, and comes back in the same folder.
- The status bar only warns about a slow connection; the exact typing times are an option in
  Preferences → General.
- The clipboard panel closes when you change tabs, unless you keep it open in its settings.
- Save and Save & connect close the host form.
- Faster with the clipboard panel open, and faster with many terminals: twelve keep fast drawing.

### Fixed

- Clipboard history no longer keeps lines with a password inside, such as pgbouncer userlist entries.
- A clip copied again keeps the host it came from.
- The apt instructions install curl first.

## [1.5.5] - 2026-11-05

### Added

- Right-click a host group in the sidebar, or a group chip on Home, to add a host to it or create a new
  group. "+ New host" on Home starts in the selected group.

### Changed

- Faster typing when the window is busy: typed keys go to the session one write at a time, so they
  no longer pile up (or arrive out of order). The status bar adds *send*, the time to hand keys over.
- Tabs you aren't looking at get their output in fewer, larger pieces, so busy background tabs
  (logs, `top`, builds) no longer slow down the one you type in. Nothing is lost.
- Copying and switching back to the window no longer reload the whole clipboard history; it's
  loaded only while the clipboard panel is open, and only when something changed.

## [1.5.4] - 2026-10-30

### Added

- A package repository at pkg.tuxshell.io: add it once and `apt upgrade` or `dnf upgrade` installs
  new TuxShell releases. TuxShell installed from it says which command updates it.
- A Website button in Preferences → About, and the app's homepage is now https://tuxshell.io.

## [1.5.3] - 2026-10-30

### Added

- Reconnect in a tab's right-click menu (Reconnect all panes for a split tab): ends the sessions
  and connects them again.
- The status bar shows how fast the active terminal answers: *echo* is how long typed keys take
  to come back from the server, *draw* how long TuxShell takes to show them. Preferences → About →
  Performance lists recent moments the window was busy and how many terminals draw on the GPU.

### Fixed

- Duplicating a host froze the window (the menu stayed open and terminals disappeared). An error
  in the host form now stays inside the form.
- A copied host no longer says its original's password is saved.
- When a server shuts down or reboots, its tab closes like after a logout (with *Close the tab when
  you log out* on). Failed connections and logins still stay open with Reconnect.
- With many tabs open, terminals could fall back to slow drawing for good. Only the 8 most recently
  shown terminals keep GPU drawing now, and the others get it back when shown.

## [1.5.2] - 2026-10-26

### Added

- KeePassXC: a host can take its password from the open KeePassXC with a reference like
  `keepassxc:ssh://user@host` (Preferences → Security → Connect to KeePassXC, then *Use KeePassXC
  for this host* in the host form). TuxShell never sees the database or its master password.

### Changed

- When you type ssh in a local shell tab, the file panel says so and offers to open that server as
  a TuxShell connection (or add it as a host), instead of showing this computer's files and typing
  local folders into the remote shell with cd here.

## [1.5.1] - 2026-10-26

### Added

- Duplicate tab (right-click a tab): opens a new connection to the same host, or the same
  split panes, right next to it.
- After a download in the file panel: Open the file, or Show in folder (the file is selected
  in your file manager).

### Fixed

- The file panel broke on servers whose login files print text (for example "ok" or a banner)
  for ssh commands: the folder path got that text in front of it, and downloads started with it.

## [1.5.0] - 2026-10-23

### Added

- Saved layouts: save open tabs with their split panes (right-click a tab → Save tab as
  layout, or Home → Layouts → Save open tabs) and open them again in one go from Home →
  Layouts or Ctrl+K. One layout can open when TuxShell starts. Panes whose host was deleted
  are skipped, with a note.
- Proxmox VE in a host's OS list, with its logo. Imports read "Proxmox" from an OS column too.
- A Detect button next to a host's operating system. Only when clicked, it reads
  `/etc/os-release` through a session that's already open to the host (it never logs in for
  this), or else the ssh server's greeting, which names Ubuntu, Debian, FreeBSD and Windows.
- Window options in Preferences → General: open the window as you left it (size and
  maximized), always maximized, or full screen; and keep it on top of other windows (X11 and
  macOS; Wayland doesn't let apps do that). The size is kept in `window.json` next to the
  settings.
- Remote desktops in their own window can share this computer's printers and smart card
  readers, pass USB devices through (beta; picked from a list of what's plugged in), or open
  one program instead of the whole desktop (RemoteApp: an alias like ||notepad or a path).
- Import Windows Remote Desktop (`.rdp`) files, several at once: address, user and domain,
  screen, sharing, sound, gateway and RemoteApp come along. Their saved passwords are
  encrypted with the Windows account's key, so they can't be read and are left out.
- Remmina imports bring printer and smart card sharing along.

### Changed

- The hosts sidebar can be resized: drag the gap between it and the terminals (double-click
  for the default width, or use ←/→ on it). Its header no longer pushes the New host button
  against the edge, and "Select" is now an icon button.
- Copy on select is on for new installs: selecting text in a terminal copies it. Existing
  settings keep their choice (Preferences → General → Copy on select).
- A shortcut can be Shift with a key, such as Shift+Space for Paste, after a warning that
  it's easy to press while typing. In text fields such a key still types.

## [1.4.3] - 2026-10-23

### Added

- "New group" in the hosts sidebar (the folder button next to New host) makes an empty
  group to drag hosts into. A group's right-click menu can now rename it (another group's
  name merges the two) or delete it; its hosts stay, ungrouped.
- `task flatpak` builds the `.flatpak` file that comes with each release, and the README explains
  how to install it.

### Fixed

- macOS: 1.4.1 and 1.4.2 opened an empty window. TuxShell starts again.
- macOS: the app and the `.dmg` showed the icon and artwork of the framework TuxShell is built
  with. They show TuxShell's own icon now, also in the macOS 26 style.
- If the app ever fails to start, the window shows what went wrong, with a button to copy
  the details, instead of staying empty.
- The `.flatpak` file from GitHub releases checks for updates again. Only a Flathub build leaves
  updates to Flathub.

## [1.4.2] - 2026-10-20

### Added

- Flatpak support: a `.flatpak` file comes with each release. In the Flatpak, ssh runs inside the sandbox
  and local shell tabs, the 1Password CLI and FreeRDP run on your system; updates come from
  Flathub, so the startup update check is left out. The manifest is in `build/flatpak/`.

### Changed

- Preferences shows where your settings file and recordings are really kept, instead of a fixed
  path.

## [1.4.1] - 2026-10-20

### Added

- Remmina import brings the connections' passwords along: those Remmina keeps in the system
  keyring and those in its own files. They're saved in your keyring when "Allow saving
  passwords" is on, like passwords from other imports.
- For hosts you already have, the import can now "Only add their passwords", which leaves the
  hosts themselves as they are. It's the default when the file has passwords to save.
- Shortcuts can be changed: Preferences → Shortcuts → Change, then press the new keys. Each can
  also be turned off or reset. TuxShell warns when a combo is already used or when the shell
  uses it too, and keeps Ctrl+C, Ctrl+D and Ctrl+Z for the terminal.
- A tab closes by itself when you log out (exit or logout). If the connection fails or drops,
  it stays open so you can read why and reconnect. Turn it off in Preferences.

### Changed

- On Home, clicking a host card only selects it. Double-click or Enter connects, and the
  right-click menu (or the pencil on the card) edits it.

### Fixed

- After a Remmina import, TuxShell no longer suggests deleting the file because of passwords in
  plain text (Remmina's aren't).

## [1.4.0] - 2026-10-15

### Added

- macOS (beta): one universal app for Apple silicon and Intel (macOS 12 or newer), as a `.dmg`.
  It isn't notarized yet, so the first start needs System Settings → Privacy & Security →
  *Open Anyway*.
  - The window keeps macOS's own close, minimize and zoom buttons, with a standard menu bar.
  - The app's shortcuts use ⌘ (⌘K quick connect, ⇧⌘L hosts, ⌘C/⌘V in the terminal), so Ctrl
    stays with the terminal; labels and Preferences → Shortcuts show the ⌘ keys.
  - Files live in `~/Library/Application Support/TuxShell`; saved passwords go to the Keychain.
  - Homebrew tools are found (`op`, `sdl-freerdp`), and the 1Password SSH agent's macOS socket
    is used.

### Fixed

- Preferences shows the real settings and recordings folders on each system.

## [1.3.0] - 2026-10-15

### Added

- 1Password: a host can sign in with a 1Password reference (`op://Vault/Item/field`). When the
  server asks for the password, TuxShell gets it from 1Password through the `op` CLI (1Password
  may ask you to approve). The value is never stored, logged or shown, and it works with
  *Allow saving passwords* off. Remote desktops use it in their own window.
  - **Check** in the host form confirms a reference works.
  - The password box explains when 1Password couldn't give the password, or when the server
    refused it.
  - Preferences → Security shows whether the 1Password CLI is installed, with setup steps.
- *Use the 1Password SSH agent* (Preferences → Security, off by default): TuxShell's ssh uses the
  SSH keys in 1Password, also through jump hosts. Hosts whose `~/.ssh/config` picks an agent keep it.
- Home: hide the "Found hosts in ~/.ssh/config" reminder with its ×. It comes back only when new
  hosts appear; hidden hosts are still listed in Import.

### Fixed

- Leftover password-channel sockets from runs that didn't close cleanly are removed at startup.

## [1.2.1] - 2026-10-15

### Fixed

- Typing, switching tabs and resizing the window no longer lag while a terminal prints a lot
  (logs, builds, `top`). Output now reaches the screen once per frame instead of in thousands of
  tiny pieces.
- Changing a setting, such as hiding the hosts panel, no longer redraws every open terminal.
- Maximizing or restoring the window resizes each terminal once, when it settles, instead of on
  every frame of the animation.

## [1.2.0] - 2026-10-15

### Added

- Remote desktops (RDP): add Windows machines as hosts and open them in their own window
  (FreeRDP 3) or inside a TuxShell tab (beta, built in, nothing extra to install).
  - Own window: shared folders, copy and paste of text and files, sound and microphone,
    quality presets, RD Gateway, multiple monitors, an SSH jump host, and readable error
    messages. Packages recommend FreeRDP.
  - Tab: copy and paste of text and files (drop files on the desktop, or Send files, and
    save what Windows copied to Downloads), resizing with the tab and Ctrl+Alt+Del. The
    password is typed each time; shared folders and sound need the own window.
  - Server certificates are pinned on first use, with a clear warning if one changes.
  - Remmina connections import with their RDP settings; RDP hosts are kept in JSON and CSV
    exports.
- Open tabs in the left panel, above your hosts. With the panel hidden they become a strip of
  icons. Drag to reorder. Preferences → General → Open tabs switches back to the strip in the
  title bar.
- Drag host groups, and hosts within a group or into another group, to put them in your own
  order (also from the right-click menu and with Alt+↑/↓). The order is remembered.
- Import preview: select all or none, and search the list.
- "Don't ask again" when closing a tab, pane or window with running sessions.

### Changed

- "Allow saving passwords" and the startup update check are now on by default for new
  installs. A password is still saved only when you enter or import one, and the update check
  only links to the new release. Your existing settings are not changed.
- The saved-password field in the host form sits under the user name.

### Fixed

- The hosts list scrollbar no longer covers the group fold arrows.

## [1.1.9] - 2026-10-14

### Added

- Connection history under Home → History: which host, when, for how long and whether it
  worked, with search and one-click reconnect. Never commands or screen content. Can be
  turned off or limited in Preferences → General.
- Session recording: start and stop it from the terminal's right-click menu, or record
  automatically per profile. Only what the terminal shows is saved, never keystrokes, as
  standard asciinema files readable only by you. A REC badge shows while recording.
- A player for recordings under History → Recordings, with speed, seeking and long pauses
  skipped.

## [1.1.8] - 2026-10-14

### Added

- File panel: a right-click menu on files and folders with rename, new folder, delete and
  permissions. Ctrl+click selects several items. Deleting always asks first.
- Edit a file in your desktop's default app; when you save it there, upload it from the panel.
  TuxShell warns before overwriting a file that changed on the server, and keeps its permissions.
- Follow the terminal: the file panel can move with `cd` in the focused terminal, using the
  folder the server's prompt reports.

## [1.1.7] - 2026-10-14

### Added

- Terminal profiles: named sets of terminal settings, made in Preferences → Profiles and
  chosen per host in the host form. Local tabs and hosts without one use Default.
- Custom colour schemes (all 16 colours plus background, text, cursor and selection).
- A background image per profile, with a shade to keep text readable.
- A pane header colour per profile, for example red for production servers.
- Scrolling options: scroll on output or when typing, mouse wheel speed, scrollbar for new panes.
- Bell options: flash, a bell icon on the pane and tab, and a short sound.
- Run on connect: a command the server runs after login, optionally keeping a shell open.
- What the Backspace and Delete keys send, for older servers.

### Changed

- Preferences are grouped into terminal profile settings and app settings.

## [1.1.6] - 2026-10-14

### Added

- Optional saved passwords for people who don't use keys or 1Password. Turn on "Allow saving
  passwords" in Preferences → Security (off by default). Passwords are kept only in your
  system keyring, never in TuxShell's files, exports or logs, and are handed to ssh privately.
- When a server asks for a password, a password box appears over the terminal, with an
  option to remember it for that host.
- A saved password can be set, changed or removed in the host form. Home shows which hosts
  have one.
- Imported CSV/Excel passwords are saved to the keyring when saving passwords is on.

### Security

- A saved password is tried only once; if the server refuses it, you're asked instead.
- Jump host prompts, host key questions and key passphrases still appear in the terminal.

## [1.1.5] - 2026-10-14

### Fixed

- The import window opened empty on some systems (seen on a fresh Fedora install).
- GNOME Software and App Center showed a generic icon and no details for TuxShell. Packages
  now include AppStream metadata, PNG icons and, for Debian/Ubuntu, the license file.

### Changed

- Clearer package description.

## [1.1.4] - 2026-10-14

### Added

- Import hosts from CSV/TSV and Excel (.xlsx) files. Columns are matched from the header row
  and can be changed; every row is previewed, with problems and already-saved hosts shown.
- Import from MobaXterm, Remmina, PuTTY (~/.putty or a Windows .reg export) and Ansible INI
  inventories.
- A CSV template to fill in and import, from the import window or Preferences → Hosts.
- Export hosts as TuxShell JSON, CSV or ssh_config, in Preferences → Hosts. Exports never
  contain passwords and are readable only by you.
- Optional operating system per host, shown as its logo on host badges.
- A bastion in an imported file can be the name of another host; it's saved as its address.

### Changed

- The import window starts with a choice of source. ~/.ssh/config import works as before.
- Preferences has a new Hosts section.

## [1.1.3] - 2026-10-14

### Added

- About page in Preferences with the version, license and project links.
- Check for updates: asks GitHub for the latest release and links to it. An optional check at
  startup (off by default) shows an Update button in the title bar when a newer version is out.

### Fixed

- The dock and app switcher showed a generic icon instead of the TuxShell icon.

## [1.1.1] - 2026-10-13

### Changed

- New app icon: a prompt whose cursor line runs on to two hosts. The title bar logo matches it.

### Fixed

- Files did nothing on Home. It now opens on this computer, in your home folder.

## [1.1.0] - 2026-10-13

### Added

- New look for the main window, after the design concepts in `docs/design/`.
- Home page with hosts, snippets and tunnels. Double-click Hosts to open the host list
  beside your sessions.
- Host status: ping shows which hosts are up, slow or down (ICMP only, can be turned off).
- Test button in the host form that tries a login and explains what went wrong.
- Snippets: saved commands you paste into a terminal from Ctrl+K.
- Tunnels: local port forwards and SOCKS proxies, bound to 127.0.0.1. Password-only hosts
  can reuse an open terminal's connection.
- Quick connect filters (hosts, snippets, tunnels, actions) and open in a split.
- Clipboard history shows which host each clip came from.

### Changed

- TuxShell opens on Home instead of a local shell, and closing the last tab returns there.
- Clipboard history opens as a floating panel from a small icon in the title bar.

## [1.0.0] - 2026-10-13

First release.

### Added

- Saved hosts with groups, tags, jump hosts and identity files, stored in SQLite.
- Import from `~/.ssh/config`, with usernames optional.
- Username prompt when connecting to a host without a saved user, with an option to save it.
- Bulk select and delete of hosts.
- Quick connect (Ctrl+K) with fuzzy search and `user@host:port` targets.
- Tabs with close all, close others and close selected.
- Split view with up to four panes per tab; merge, detach and maximize panes.
- Broadcast typing to the panes of a tab, with per-pane exclusion.
- Shared SSH connections (OpenSSH ControlMaster), so splits and the file browser reuse a login.
- File browser panel: browse, download, upload by picker or drag-and-drop.
- Encrypted clipboard history with pinned clips and configurable retention.
- Preferences: fonts, spacing, weights, cursor, colour schemes, scrollback, copy on select,
  right-click paste, bell, close confirmation and local shell.
- Terminal right-click menu with copy, paste, set title, splits, read only, scrollbar and zoom.
- Ctrl+mouse wheel and Ctrl+= / Ctrl+- / Ctrl+0 text zoom.
- Dark and light themes, or follow the system.
- Packages for Fedora/RHEL (.rpm), Debian/Ubuntu (.deb) and an AppImage.

[1.13.2]: https://github.com/vgrigolaia/tuxshell/releases/tag/v1.13.2
[1.13.1]: https://github.com/vgrigolaia/tuxshell/releases/tag/v1.13.1
[1.13.0]: https://github.com/vgrigolaia/tuxshell/releases/tag/v1.13.0
[1.12.1]: https://github.com/vgrigolaia/tuxshell/releases/tag/v1.12.1
[1.12.0]: https://github.com/vgrigolaia/tuxshell/releases/tag/v1.12.0
[1.11.0]: https://github.com/vgrigolaia/tuxshell/releases/tag/v1.11.0
[1.10.0]: https://github.com/vgrigolaia/tuxshell/releases/tag/v1.10.0
[1.9.1]: https://github.com/vgrigolaia/tuxshell/releases/tag/v1.9.1
[1.9.0]: https://github.com/vgrigolaia/tuxshell/releases/tag/v1.9.0
[1.8.2]: https://github.com/vgrigolaia/tuxshell/releases/tag/v1.8.2
[1.8.1]: https://github.com/vgrigolaia/tuxshell/releases/tag/v1.8.1
[1.8.0]: https://github.com/vgrigolaia/tuxshell/releases/tag/v1.8.0
[1.7.0]: https://github.com/vgrigolaia/tuxshell/releases/tag/v1.7.0
[1.6.0]: https://github.com/vgrigolaia/tuxshell/releases/tag/v1.6.0
[1.5.5]: https://github.com/vgrigolaia/tuxshell/releases/tag/v1.5.5
[1.5.4]: https://github.com/vgrigolaia/tuxshell/releases/tag/v1.5.4
[1.5.3]: https://github.com/vgrigolaia/tuxshell/releases/tag/v1.5.3
[1.5.2]: https://github.com/vgrigolaia/tuxshell/releases/tag/v1.5.2
[1.5.1]: https://github.com/vgrigolaia/tuxshell/releases/tag/v1.5.1
[1.5.0]: https://github.com/vgrigolaia/tuxshell/releases/tag/v1.5.0
[1.4.3]: https://github.com/vgrigolaia/tuxshell/releases/tag/v1.4.3
[1.4.2]: https://github.com/vgrigolaia/tuxshell/releases/tag/v1.4.2
[1.4.1]: https://github.com/vgrigolaia/tuxshell/releases/tag/v1.4.1
[1.4.0]: https://github.com/vgrigolaia/tuxshell/releases/tag/v1.4.0
[1.3.0]: https://github.com/vgrigolaia/tuxshell/releases/tag/v1.3.0
[1.2.1]: https://github.com/vgrigolaia/tuxshell/releases/tag/v1.2.1
[1.2.0]: https://github.com/vgrigolaia/tuxshell/releases/tag/v1.2.0
[1.1.9]: https://github.com/vgrigolaia/tuxshell/releases/tag/v1.1.9
[1.1.8]: https://github.com/vgrigolaia/tuxshell/releases/tag/v1.1.8
[1.1.7]: https://github.com/vgrigolaia/tuxshell/releases/tag/v1.1.7
[1.1.6]: https://github.com/vgrigolaia/tuxshell/releases/tag/v1.1.6
[1.1.5]: https://github.com/vgrigolaia/tuxshell/releases/tag/v1.1.5
[1.1.4]: https://github.com/vgrigolaia/tuxshell/releases/tag/v1.1.4
[1.1.3]: https://github.com/vgrigolaia/tuxshell/releases/tag/v1.1.3
[1.1.1]: https://github.com/vgrigolaia/tuxshell/releases/tag/v1.1.1
[1.1.0]: https://github.com/vgrigolaia/tuxshell/releases/tag/v1.1.0
[1.0.0]: https://github.com/vgrigolaia/tuxshell/releases/tag/v1.0.0
