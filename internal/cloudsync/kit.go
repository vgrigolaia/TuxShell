package cloudsync

import (
	"bytes"
	"errors"
	"html"
	"html/template"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/vgrigolaia/tuxshell/internal/e2e"
)

// The Emergency Kit is a page the user prints or keeps somewhere safe. It is written straight to a file the user
// chose (0600) and opened in the browser: the Secret Key never goes through the app's own window.
var kitPage = template.Must(template.New("kit").Parse(`<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><title>TuxShell Emergency Kit</title>
<meta name="tuxshell:email" content="{{.Email}}"><meta name="tuxshell:server" content="{{.Server}}">
<style>
body{font-family:system-ui,sans-serif;max-width:640px;margin:40px auto;padding:0 20px;color:#111;line-height:1.5}
h1{font-size:22px;margin-bottom:4px}.sub{color:#555;margin-top:0}
.box{border:2px solid #111;border-radius:10px;padding:16px 20px;margin:20px 0}
.label{font-size:12px;text-transform:uppercase;letter-spacing:.06em;color:#555}
.value{font-family:ui-monospace,monospace;font-size:18px;word-break:break-all;margin:4px 0 14px}
.blank{border-bottom:1px solid #999;height:28px;margin:4px 0 14px}
li{margin:6px 0}@media print{.noprint{display:none}}
</style></head><body>
<h1>TuxShell Emergency Kit</h1>
<p class="sub">Made {{.Date}}. Keep it private: print it or save it in your password manager, then delete this file.</p>
<div class="box">
<div class="label">Email</div><div class="value">{{.Email}}</div>
<div class="label">Secret Key</div><div class="value">{{.SecretKey}}</div>
<div class="label">Password (write it here by hand, or leave it out)</div><div class="blank"></div>
<div class="label">Sync service</div><div class="value">{{.Server}}</div>
</div>
<ul>
<li>To use sync on another computer: TuxShell → Sync &amp; Teams (the cloud button in the title bar) → I have an account. Choose "Load from Emergency Kit" and pick this file, or paste the Secret Key, then type your password.</li>
<li>Your hosts are encrypted with your password and the Secret Key together. The sync service can't read them and can't reset either one for you.</li>
<li>If you lose both the password and this Secret Key, the synced copy can't be opened. The hosts on your computers stay there.</li>
</ul>
<p class="noprint"><button onclick="print()">Print</button></p>
</body></html>
`))

// writeKit writes the Emergency Kit to path with 0600 permissions.
func writeKit(path, email, server, secretKey string) error {
	var b bytes.Buffer
	err := kitPage.Execute(&b, map[string]string{
		"Email": email, "Server": server, "SecretKey": secretKey, "Date": time.Now().Format("2 January 2006"),
	})
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(b.Bytes()); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Chmod(0o600); err != nil { // an existing file keeps its old mode otherwise
		_ = f.Close()
		return err
	}
	return f.Close()
}

// KitInfo is what the frontend learns from a loaded Emergency Kit. The Secret Key itself stays in Go.
type KitInfo struct {
	File   string `json:"file"`
	Email  string `json:"email"`
	Server string `json:"server"`
}

// maxKitSize caps how much of a chosen file is read: a kit is a few KB.
const maxKitSize = 1 << 20

var (
	// "TS2" (or the older "TS1") then 55 base32 letters, with or without the dashes or spaces between groups.
	kitKeyRe  = regexp.MustCompile(`(?i)TS[12](?:[ \t-]*[A-Z2-7]){55}`)
	kitMetaRe = regexp.MustCompile(`<meta name="tuxshell:(email|server)" content="([^"]*)">`)
)

// errNoKitKey and errManyKitKeys are shown to the user as they are (lowercase first letter; the UI capitalizes).
var (
	errNoKitKey    = errors.New("no TuxShell Secret Key was found in this file")
	errManyKitKeys = errors.New("this file has more than one Secret Key; paste the right one instead")
)

// readKit finds the Secret Key (and the email and server, in kits made by TuxShell) in a saved Emergency Kit or any
// text file the key was pasted into.
func readKit(path string) (e2e.SecretKey, KitInfo, error) {
	var sk e2e.SecretKey
	info := KitInfo{File: filepath.Base(path)}
	f, err := os.Open(path)
	if err != nil {
		return sk, info, err
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, maxKitSize))
	if err != nil {
		return sk, info, err
	}
	found, typo := 0, false
	for _, m := range kitKeyRe.FindAll(b, 8) {
		k, err := e2e.ParseSecretKey(string(m))
		if err != nil {
			typo = true
			continue
		}
		if found > 0 && k != sk {
			return e2e.SecretKey{}, info, errManyKitKeys
		}
		sk, found = k, found+1
	}
	if found == 0 {
		if typo {
			return sk, info, e2e.ErrSecretKeyTypo
		}
		return sk, info, errNoKitKey
	}
	for _, m := range kitMetaRe.FindAllSubmatch(b, 4) {
		v := html.UnescapeString(string(m[2]))
		if string(m[1]) == "email" {
			info.Email = v
		} else {
			info.Server = v
		}
	}
	return sk, info, nil
}
