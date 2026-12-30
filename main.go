package main

import (
	"context"
	"embed"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/vgrigolaia/tuxshell/internal/applock"
	"github.com/vgrigolaia/tuxshell/internal/askpass"
	"github.com/vgrigolaia/tuxshell/internal/backgrounds"
	"github.com/vgrigolaia/tuxshell/internal/cliphist"
	"github.com/vgrigolaia/tuxshell/internal/cloudsync"
	"github.com/vgrigolaia/tuxshell/internal/console"
	"github.com/vgrigolaia/tuxshell/internal/files"
	"github.com/vgrigolaia/tuxshell/internal/hostio"
	"github.com/vgrigolaia/tuxshell/internal/hostkeys"
	"github.com/vgrigolaia/tuxshell/internal/hosts"
	"github.com/vgrigolaia/tuxshell/internal/keepassxc"
	"github.com/vgrigolaia/tuxshell/internal/keygen"
	"github.com/vgrigolaia/tuxshell/internal/login"
	"github.com/vgrigolaia/tuxshell/internal/onepassword"
	"github.com/vgrigolaia/tuxshell/internal/osdetect"
	"github.com/vgrigolaia/tuxshell/internal/platform"
	"github.com/vgrigolaia/tuxshell/internal/rdp"
	"github.com/vgrigolaia/tuxshell/internal/recordings"
	"github.com/vgrigolaia/tuxshell/internal/secrets"
	"github.com/vgrigolaia/tuxshell/internal/serial"
	"github.com/vgrigolaia/tuxshell/internal/settings"
	"github.com/vgrigolaia/tuxshell/internal/sshcmd"
	"github.com/vgrigolaia/tuxshell/internal/sshconfig"
	"github.com/vgrigolaia/tuxshell/internal/status"
	"github.com/vgrigolaia/tuxshell/internal/terminal"
	"github.com/vgrigolaia/tuxshell/internal/tunnels"
	"github.com/vgrigolaia/tuxshell/internal/updates"
	"github.com/vgrigolaia/tuxshell/internal/vstheme"
)

// The built frontend is embedded into the binary.
//
//go:embed all:frontend/dist
var assets embed.FS

func init() {
	// Registered events get typed bindings in the frontend.
	application.RegisterEvent[terminal.DataEvent](terminal.EventData)
	application.RegisterEvent[terminal.ExitEvent](terminal.EventExit)
	application.RegisterEvent[terminal.RecordingEvent](terminal.EventRecording)
	application.RegisterEvent[application.Void](cliphist.EventChanged)
	application.RegisterEvent[files.DropEvent](files.EventDropped)
	application.RegisterEvent[files.EditEvent](files.EventEdited)
	application.RegisterEvent[files.CopyProgress](files.EventCopyProgress)
	application.RegisterEvent[int](eventConfirmClose)
	application.RegisterEvent[[]status.Result](status.EventChanged)
	application.RegisterEvent[application.Void](tunnels.EventChanged)
	application.RegisterEvent[application.Void](hosts.EventHistoryChanged)
	application.RegisterEvent[application.Void](rdp.EventChanged)
	application.RegisterEvent[rdp.FilesEvent](rdp.EventFiles)
	application.RegisterEvent[login.PasswordRequest](login.EventPassword)
	application.RegisterEvent[string](login.EventDone)
	application.RegisterEvent[applock.Status](applock.EventChanged)
}

// eventConfirmClose asks the frontend to confirm closing the window while
// sessions are live; it carries the number of live sessions.
const eventConfirmClose = "app:confirm-close"

func main() {
	// ssh runs this binary as its askpass helper; answer and exit before
	// anything of the app starts.
	if askpass.IsHelper() {
		os.Exit(askpass.Helper(os.Args[1:]))
	}
	platform.AddToolDirs()

	dbPath, err := hosts.DefaultPath()
	if err != nil {
		log.Fatal(err)
	}
	store, err := hosts.Open(dbPath)
	if err != nil {
		log.Fatalf("open host store: %v", err)
	}
	// Hosts of team vaults have their own file. Everything that connects uses
	// allHosts; import, export, ssh_config and personal sync use only store.
	teamHosts, err := hosts.OpenTeams(filepath.Join(filepath.Dir(dbPath), "teams.db"))
	if err != nil {
		log.Fatalf("open team hosts: %v", err)
	}
	allHosts := hosts.Book{Store: store, Teams: teamHosts}

	settingsPath, err := settings.DefaultPath()
	if err != nil {
		log.Fatal(err)
	}
	prefs := settings.NewService(settingsPath)

	sshConfigPath, err := sshconfig.DefaultPath()
	if err != nil {
		log.Fatal(err)
	}

	// Shared ssh connections let the file browser reuse a terminal's login.
	// Without a usable socket directory, sessions just don't share.
	// Each run has its own folder, so closing a host's last tab can close its
	// connection without touching another TuxShell's sessions.
	controlDir, err := sshcmd.ControlDir()
	if err == nil {
		var unlock func()
		if controlDir, unlock, err = sshcmd.InstanceDir(controlDir); err == nil {
			// Held (not just referenced) until main returns, so the lock lasts the whole run.
			defer unlock()
		}
	}
	if err != nil {
		log.Printf("ssh connection sharing disabled: %v", err)
		controlDir = ""
	}
	resolver := sshcmd.Resolver{Store: store, Teams: teamHosts, ControlDir: controlDir, RemoteCommand: func(h hosts.Host) string {
		return prefs.Get().Settings.ProfileFor(h.Profile).RemoteCommand()
	}, Agent: func() string {
		if !prefs.Get().Settings.OnePasswordAgent {
			return ""
		}
		if sock := onepassword.AgentSocket(); onepassword.AgentRunning(sock) {
			return sock
		}
		return ""
	}}
	if !sshcmd.CanShare {
		resolver.Shells = &sshcmd.Shells{}
	}

	var app *application.App
	fileBrowser, recordDrop := files.NewService(resolver, func() ([]string, error) {
		return app.Dialog.OpenFile().
			CanChooseFiles(true).
			SetTitle("Upload files").
			SetButtonText("Upload").
			PromptForMultipleSelection()
	})
	files.UseEvents(fileBrowser, func(name string, data any) { app.Event.Emit(name, data) })
	hostFiles := hostio.NewService(store, func(title string, filters []hostio.Filter, many bool) ([]string, error) {
		d := app.Dialog.OpenFile().CanChooseFiles(true).SetTitle(title).SetButtonText("Open")
		for _, f := range filters {
			d.AddFilter(f.Name, f.Pattern)
		}
		d.AddFilter("All files", "*")
		if many {
			return d.PromptForMultipleSelection()
		}
		path, err := d.PromptForSingleSelection()
		return []string{path}, err
	}, func(title, filename string, filters []hostio.Filter) (string, error) {
		opts := &application.SaveFileDialogOptions{Title: title, Filename: filename, ButtonText: "Export", CanCreateDirectories: true}
		for _, f := range filters {
			opts.Filters = append(opts.Filters, application.FileFilter{DisplayName: f.Name, Pattern: f.Pattern})
		}
		d := app.Dialog.SaveFile()
		d.SetOptions(opts)
		return d.PromptForSingleSelection()
	})
	backgroundDir, err := backgrounds.DefaultDir()
	if err != nil {
		log.Fatal(err)
	}
	images := backgrounds.NewService(backgroundDir, func() (string, error) {
		return app.Dialog.OpenFile().CanChooseFiles(true).SetTitle("Background image").SetButtonText("Choose").
			AddFilter("Images", "*.png;*.jpg;*.jpeg;*.webp").PromptForSingleSelection()
	}, func() []string {
		cur := prefs.Get().Settings
		used := []string{cur.Terminal.Background}
		for _, p := range cur.Profiles {
			used = append(used, p.Profile.Background)
		}
		return used
	})
	vsThemes := vstheme.NewService(func() (string, error) {
		d := app.Dialog.OpenFile().CanChooseFiles(true).SetTitle("Import a VS Code theme").SetButtonText("Import").
			AddFilter("VS Code theme", "*.json;*.jsonc")
		// Installed VS Code themes live in ~/.vscode/extensions/<extension>/themes/.
		if home, err := os.UserHomeDir(); err == nil {
			if dir := filepath.Join(home, ".vscode", "extensions"); isDir(dir) {
				d.SetDirectory(dir)
			}
		}
		return d.PromptForSingleSelection()
	})
	// Optional app lock (Preferences → Security). Locked calls are refused in the services themselves.
	appLock := applock.NewService(filepath.Dir(settingsPath), platform.RuntimeDir(), func(st applock.Status) {
		app.Event.Emit(applock.EventChanged, st)
	})

	clips := cliphist.NewService(
		filepath.Join(filepath.Dir(dbPath), "clipboard.db"),
		func() (string, bool) { return app.Clipboard.Text() },
		func() { app.Event.Emit(cliphist.EventChanged) },
	)
	hostStatus := status.NewService(allHosts, resolver,
		func() bool { return prefs.Get().Settings.HostStatus },
		func(r []status.Result) { app.Event.Emit(status.EventChanged, r) },
	)
	forwards := tunnels.NewService(allHosts, resolver, func() { app.Event.Emit(tunnels.EventChanged) })
	// Saved passwords answer ssh's prompts through a private socket next to
	// the control sockets; without that directory they stay in the terminal.
	keyring := secrets.New()
	logins := login.New(allHosts, keyring,
		func() bool { return prefs.Get().Settings.SavePasswords },
		func(name string, data any) { app.Event.Emit(name, data) },
	)
	kpxc := &keepassxc.Client{Keyring: secrets.SystemKeyring()}
	vault := passwordManagers{kpxc: kpxc}
	login.UseVault(logins, vault)
	store.OnDelete = logins.HostsDeleted

	// Sync (Preferences → Sync and Teams): off until the user signs in. sync.db sits next to hosts.db.
	syncState, err := cloudsync.OpenState(filepath.Join(filepath.Dir(dbPath), "sync.db"))
	if err != nil {
		log.Fatalf("open sync state: %v", err)
	}
	cloudSync := cloudsync.NewService(cloudsync.AppLocal{Store: store, Settings: prefs, Teams: teamHosts}, syncState, secrets.SystemKeyring(), filepath.Dir(dbPath),
		func(name string, data any) { app.Event.Emit(name, data) },
		func(filename string) (string, error) {
			d := app.Dialog.SaveFile()
			d.SetOptions(&application.SaveFileDialogOptions{Title: "Save the Emergency Kit", Filename: filename, ButtonText: "Save",
				CanCreateDirectories: true, Filters: []application.FileFilter{{DisplayName: "Web page", Pattern: "*.html"}}})
			return d.PromptForSingleSelection()
		},
		func() (string, error) {
			return app.Dialog.OpenFile().CanChooseFiles(true).SetTitle("Load your Emergency Kit").SetButtonText("Load").
				AddFilter("Emergency Kit", "*.html;*.htm;*.txt").AddFilter("All files", "*").PromptForSingleSelection()
		},
		platform.Open)
	cloudsync.UseTeams(cloudSync, teamHosts)
	teamHosts.OnDelete = logins.HostsDeleted
	teamHosts.OnChange = func() { cloudsync.LocalChanged(cloudSync) }
	store.OnChange = func() { cloudsync.LocalChanged(cloudSync) }
	prefs.OnChange = func() { cloudsync.LocalChanged(cloudSync) }
	hostio.UsePasswords(hostFiles, func() bool { return prefs.Get().Settings.SavePasswords }, func(id int64, password string) error { return logins.SavePassword(id, password, "") })
	socketDir := controlDir
	if runtime.GOOS == "windows" { // no shared connections, so no folder for them
		if socketDir, err = platform.PrivateDir(); err != nil {
			log.Printf("private folder: %v", err)
			socketDir = ""
		}
	}
	if exe, err := os.Executable(); err != nil || socketDir == "" {
		log.Printf("saved passwords unavailable: no executable path or private socket directory")
	} else if err := logins.Start(socketDir, exe); err != nil {
		log.Printf("saved passwords unavailable: %v", err)
	}

	if resolver.Shells != nil {
		resolver.Shells.Auth = logins
		tunnels.UseSavedPasswords(forwards, logins)
	}

	// Remote desktops open in FreeRDP's own window; saved passwords come from
	// the keyring like ssh's.
	remoteDesktops := rdp.NewService(allHosts, resolver, rdpPasswords{hosts: allHosts, keyring: keyring, logins: logins, vault: vault,
		enabled: func() bool { return prefs.Get().Settings.SavePasswords }},
		func() string { return prefs.Get().Settings.RDPClient },
		func(name string, data any) { app.Event.Emit(name, data) })

	// Remote desktops in tabs reach their server through a loopback relay.
	if relay, err := rdp.StartRelay(); err != nil {
		log.Printf("remote desktops in tabs unavailable: %v", err)
	} else {
		rdp.UseRelay(remoteDesktops, relay)
	}
	rdp.UseFolderPicker(remoteDesktops, func() (string, error) {
		return app.Dialog.OpenFile().CanChooseDirectories(true).CanChooseFiles(false).
			SetTitle("Folder to share with the remote desktop").SetButtonText("Share").PromptForSingleSelection()
	})
	rdp.UseFilePicker(remoteDesktops, func() ([]string, error) {
		return app.Dialog.OpenFile().CanChooseFiles(true).
			SetTitle("Send files to the remote desktop").SetButtonText("Send").PromptForMultipleSelection()
	})

	terminals := terminal.NewService(func(name string, data any) {
		app.Event.Emit(name, data)
	}, resolver, prefs.Shell)
	terminal.SetAuth(terminals, logins)
	terminal.SetSerial(terminals, func(id int64) (console.Console, error) {
		h, err := allHosts.Get(id)
		if err != nil || h.Protocol != hosts.ProtocolSerial {
			return nil, nil // the resolver says what's wrong with a host that isn't there
		}
		if err := h.Validate(); err != nil {
			return nil, err
		}
		return serial.Open(h.Serial)
	})
	recordingDir, err := recordings.DefaultDir()
	if err != nil {
		log.Fatal(err)
	}
	terminal.SetRecordings(terminals, recordingDir)
	// Connection history: which host, when and for how long, never what was typed or shown.
	if err := store.CloseOpenVisits(); err != nil {
		log.Printf("history: %v", err)
	}
	terminal.SetHistory(terminals, hosts.Recorder{
		Store:   store,
		Get:     allHosts.Get,
		Enabled: func() bool { return prefs.Get().Settings.History.Enabled },
		Limits: func() hosts.HistoryLimits {
			h := prefs.Get().Settings.History
			return hosts.HistoryLimits{Days: h.Days, Max: h.Max}
		},
		Changed: func() { app.Event.Emit(hosts.EventHistoryChanged) },
	})
	// Closing the last tab of a shared ssh connection (or quitting) closes it,
	// unless a tunnel still rides on it.
	terminal.SetRelease(terminals, sshcmd.SharedPath, func(path string) {
		if tunnels.SharesConnection(forwards, path) {
			return
		}
		if resolver.Shells != nil {
			resolver.Shells.Close(path)
			return
		}
		if cmd, err := sshcmd.CloseShared(path); err == nil {
			runBriefly(cmd, 5*time.Second)
		}
	})

	app = application.New(application.Options{
		Name:        "TuxShell",
		Description: "SSH connection manager",
		// GNOME matches the window to build/linux/tuxshell.desktop (StartupWMClass)
		// by this id, which is how the dock finds our icon. The program name stays
		// "tuxshell" so WebKit keeps its data in the same folders.
		Linux: application.LinuxOptions{
			ApplicationID: "io.github.vgrigolaia.TuxShell",
			ProgramName:   "tuxshell",
		},
		Mac: application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
		Services: []application.Service{
			application.NewService(terminals),
			application.NewService(logins.Service()),
			application.NewService(hosts.NewService(store)),
			application.NewService(hosts.NewTeamHostService(allHosts, logins.CopyPassword)),
			application.NewService(&serial.Service{}),
			application.NewService(osdetect.NewService(resolver)),
			application.NewService(hostkeys.NewService(resolver)),
			application.NewService(keygen.NewService(keyServers{files.NewAuthorizer(resolver), resolver})),
			application.NewService(sshconfig.NewService(store, sshConfigPath)),
			application.NewService(hostFiles),
			application.NewService(clips),
			application.NewService(fileBrowser),
			application.NewService(prefs),
			application.NewService(hostStatus),
			application.NewService(hosts.NewSnippetService(store)),
			application.NewService(hosts.NewHistoryService(store)),
			application.NewService(recordings.NewService(recordingDir)),
			application.NewService(forwards),
			application.NewService(updates.NewService()),
			application.NewService(images),
			application.NewService(vsThemes),
			application.NewService(remoteDesktops),
			application.NewService(&onepassword.Service{}),
			application.NewService(&keepassxc.Service{Client: kpxc}),
			application.NewService(cloudSync),
			application.NewService(cloudsync.NewTeamService(cloudSync)),
			application.NewService(appLock),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
	})

	// Frameless: the frontend draws its own title bar and window controls.
	// macOS apps need a menu bar; its Edit menu also makes ⌘C/⌘V/⌘A work in
	// text fields.
	if runtime.GOOS == "darwin" {
		menu := application.NewMenu()
		menu.AddRole(application.AppMenu)
		menu.AddRole(application.EditMenu)
		menu.AddRole(application.WindowMenu)
		app.Menu.SetApplicationMenu(menu)
	}

	// Window options (Preferences → General → Window) and how the window was
	// when TuxShell last closed.
	windowPrefs := prefs.Get().Settings.Window
	windowStatePath := settings.WindowStatePath(settingsPath)
	last := settings.LoadWindowState(windowStatePath)
	width, height := 1280, 800
	if last.Width > 0 {
		width, height = last.Width, last.Height
	}
	startState := application.WindowStateNormal
	switch {
	case windowPrefs.Start == "fullscreen":
		startState = application.WindowStateFullscreen
	case windowPrefs.Start == "maximized", windowPrefs.Start == "last" && last.Maximized:
		startState = application.WindowStateMaximised
	}

	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:       "TuxShell",
		Width:       width,
		Height:      height,
		MinWidth:    settings.MinWindowWidth,
		MinHeight:   settings.MinWindowHeight,
		StartState:  startState,
		AlwaysOnTop: windowPrefs.AlwaysOnTop,
		// Linux: our own title bar instead of the window manager's. macOS keeps
		// its close/minimize/zoom buttons, over our title bar.
		Frameless:        runtime.GOOS != "darwin",
		Mac:              application.MacWindow{TitleBar: application.MacTitleBarHiddenInset},
		EnableFileDrop:   true,
		BackgroundColour: application.NewRGB(0x08, 0x09, 0x0C),
		URL:              "/",
	})

	if runtime.GOOS == "windows" && startState == application.WindowStateNormal {
		// Windows doesn't fit a window to a small or scaled screen, which would put our title bar out of reach.
		app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
			screen := app.Screen.GetPrimary()
			if screen == nil {
				return
			}
			if area := screen.WorkArea; width > area.Width || height > area.Height {
				window.SetSize(min(width, area.Width), min(height, area.Height))
				window.Center()
			}
		})
	}

	// Closing with live sessions (title bar button or the window manager) asks
	// first. The frontend hangs the sessions up and closes again once confirmed.
	window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if n := terminals.LiveCount(); n > 0 && prefs.Get().Settings.Terminal.ConfirmClose {
			e.Cancel()
			app.Event.Emit(eventConfirmClose, n)
			return
		}
		// Remember the size for next time. A maximized or fullscreen window keeps
		// the last normal size, so un-maximizing later goes back to it.
		state := settings.LoadWindowState(windowStatePath)
		state.Maximized = window.IsMaximised()
		if !state.Maximized && !window.IsFullscreen() {
			state.Width, state.Height = window.Size()
		}
		if err := settings.SaveWindowState(windowStatePath, state); err != nil {
			log.Printf("save window size: %v", err)
		}
	})

	// Wayland only lets the focused app read the clipboard, so capture what
	// was copied elsewhere each time the window regains focus. Off the event
	// goroutine, since the clipboard read hops to the main thread.
	window.OnWindowEvent(events.Common.WindowFocus, func(*application.WindowEvent) {
		go clips.CaptureSystem()
	})

	// Files dropped on the file panel are uploaded to the folder it shows.
	window.OnWindowEvent(events.Common.WindowFilesDropped, func(e *application.WindowEvent) {
		target := e.Context().DropTargetDetails()
		if target == nil {
			return
		}
		// Files dropped on a remote desktop tab are offered for pasting there.
		if key, ok := strings.CutPrefix(target.ElementID, rdp.DropPrefix); ok {
			paths := e.Context().DroppedFiles()
			go func() {
				offered, err := rdp.Dropped(remoteDesktops, key, paths)
				ev := rdp.FilesEvent{Key: key, Files: offered}
				if err != nil {
					ev.Error = err.Error()
				}
				app.Event.Emit(rdp.EventFiles, ev)
			}()
			return
		}
		if target.ElementID != "file-panel" {
			return
		}
		if paths := e.Context().DroppedFiles(); len(paths) > 0 {
			app.Event.Emit(files.EventDropped, recordDrop(paths))
		}
	})

	cloudsync.Start(context.Background(), cloudSync)
	go applock.Start(app.Context(), appLock)

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

// rdpPasswords gives remote desktops their password: from 1Password when the
// host has a reference, else the saved one while "Allow saving passwords" is on.
type rdpPasswords struct {
	hosts   hosts.Book
	keyring *secrets.Store
	logins  *login.Manager
	enabled func() bool
	vault   passwordManagers
}

// passwordManagers reads a host's password reference from 1Password (op://…)
// or KeePassXC (keepassxc:…).
type passwordManagers struct {
	op   onepassword.Client
	kpxc *keepassxc.Client
}

func (v passwordManagers) Read(ctx context.Context, ref string) (string, error) {
	if keepassxc.IsRef(ref) {
		return v.kpxc.Read(ctx, ref)
	}
	return v.op.Read(ctx, ref)
}

func (p rdpPasswords) Saved(id int64, target string) (string, error) {
	h, now, err := p.hosts.Lookup(id)
	if err != nil {
		return "", err
	}
	if now != target {
		// A teammate changed the host while this connection was being made.
		return "", hosts.ErrTargetChanged
	}
	if h.PasswordRef != "" {
		return p.vault.Read(context.Background(), h.PasswordRef)
	}
	if !p.enabled() || !h.PasswordSaved {
		return "", nil
	}
	if pw, err := p.keyring.Get(id); err == nil {
		return pw, nil
	}
	return "", nil
}

func (p rdpPasswords) Save(id int64, password, target string) error {
	if !p.enabled() {
		return login.ErrDisabled
	}
	return p.logins.SavePassword(id, password, target)
}

// runBriefly runs cmd, killing it if it takes longer than limit.
func runBriefly(cmd *exec.Cmd, limit time.Duration) {
	if cmd.Start() != nil {
		return
	}
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(limit):
		_ = cmd.Process.Kill()
		<-done
	}
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
