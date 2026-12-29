package rdp

import (
	"errors"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"

	"github.com/vgrigolaia/tuxshell/internal/hosts"
)

// Windows opens remote desktops with its own Remote Desktop Connection (mstsc), which reads its options from an .rdp
// file. Since April 2026 it asks before each connection from such a file which of the things to share it may share;
// TuxShell leaves that to the user.

var driveRe = regexp.MustCompile(`^([A-Za-z]):[\\/]?$`)

// File returns the text of an .rdp file for h. password is c.Password as only Windows can encrypt it (protect), in hex,
// or "": then mstsc asks for it. note says which options mstsc doesn't have.
func File(h hosts.Host, c Connection, password string) (text, note string, err error) {
	if h.Protocol != hosts.ProtocolRDP {
		return "", "", errors.New("not a remote desktop host")
	}
	r := h.RDP
	var b strings.Builder
	str := func(key, v string) {
		if !safe(v) {
			err = errors.New("a value contains a line break")
		}
		b.WriteString(key + ":s:" + v + "\r\n")
	}
	num := func(key string, v int) { fmt.Fprintf(&b, "%s:i:%d\r\n", key, v) }
	on := func(key string, v bool) {
		n := 0
		if v {
			n = 1
		}
		num(key, n)
	}

	str("full address", net.JoinHostPort(strings.Trim(c.Server, "[]"), strconv.Itoa(c.Port)))
	if h.User != "" {
		user := h.User
		if r.Domain != "" {
			user = r.Domain + `\` + user
		}
		str("username", user)
	}
	if password != "" {
		b.WriteString("password 51:b:" + password + "\r\n")
	}
	num("prompt for credentials", 0)
	// mstsc checks the certificate itself and asks when Windows doesn't trust it.
	num("authentication level", 2)
	num("enablecredsspsupport", 1)

	// Display.
	if r.RemoteApp.Program != "" {
		num("remoteapplicationmode", 1)
		str("remoteapplicationprogram", r.RemoteApp.Program)
		str("remoteapplicationname", r.RemoteApp.Name)
		str("remoteapplicationcmdline", r.RemoteApp.Args)
	} else {
		full := r.Window == "fullscreen"
		mode := 1
		if full {
			mode = 2
		}
		num("screen mode id", mode)
		on("use multimon", full && r.Multimon)
		if r.Size == "fixed" || !full {
			num("desktopwidth", r.Width)
			num("desktopheight", r.Height)
		}
		on("dynamic resolution", r.Size != "fixed")
	}

	// Sharing.
	on("redirectclipboard", r.Clipboard)
	drives, missing := "", []string{}
	for _, f := range r.Folders {
		if m := driveRe.FindStringSubmatch(f.Path); m != nil {
			drives += strings.ToUpper(m[1]) + `:\;`
		} else {
			missing = append(missing, f.Name)
		}
	}
	if r.HomeFolder {
		missing = append(missing, "home folder")
	}
	str("drivestoredirect", drives)
	if len(missing) > 0 {
		note = "Not shared: " + strings.Join(missing, ", ") + ". Windows can only share whole drives."
	}
	on("redirectprinters", r.Printers)
	on("redirectsmartcards", r.SmartCards)
	// Shared by default if the file doesn't say.
	on("redirectcomports", false)
	on("redirectwebauthn", false)
	on("redirectlocation", false)
	str("devicestoredirect", "")
	str("usbdevicestoredirect", "")
	str("camerastoredirect", "")

	// Sound.
	switch r.Sound {
	case "local":
		num("audiomode", 0)
	case "remote":
		num("audiomode", 1)
	default:
		num("audiomode", 2)
	}
	on("audiocapturemode", r.Microphone)

	// Quality.
	link, depth := 7, 32
	switch r.Quality {
	case "best":
		link = 6
	case "low":
		link, depth = 1, 16
	}
	num("connection type", link)
	on("networkautodetect", link == 7)
	on("bandwidthautodetect", link == 7)
	num("session bpp", depth)
	on("disable wallpaper", r.Quality == "low")
	on("disable themes", r.Quality == "low")
	on("allow font smoothing", r.Quality != "low")
	on("allow desktop composition", r.Quality != "low")

	if g := r.Gateway; g.Host != "" {
		str("gatewayhostname", net.JoinHostPort(strings.Trim(g.Host, "[]"), strconv.Itoa(g.Port)))
		num("gatewayusagemethod", 1)
		num("gatewayprofileusagemethod", 1)
		// A user of its own can't be in the file: mstsc asks for that login.
		on("promptcredentialonce", g.User == "" || g.User == h.User && (g.Domain == "" || g.Domain == r.Domain))
	} else {
		num("gatewayusagemethod", 0)
	}
	num("autoreconnection enabled", 1)
	if err != nil {
		return "", "", err
	}
	return b.String(), note, nil
}

var notInName = regexp.MustCompile(`[^\p{L}\p{N} _-]+`)

// fileName is what mstsc shows in the window's title.
func fileName(host string) string {
	name := []rune(notInName.ReplaceAllString(host, "_"))
	return "TuxShell - " + string(name[:min(len(name), 60)]) + ".rdp"
}
