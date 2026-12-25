// Package n7car bridges Android media controls and sign-in web views.
package n7car

import (
	"context"
	"encoding/json"
	"time"

	"github.com/egoist/mygo"
)

func Available() bool { return mygo.Native("n7car").Available() }
func Call(ctx context.Context, method string, args, result any) error {
	return mygo.Native("n7car").Call(ctx, method, args, result)
}
func OnCommand(fn func(string, time.Duration)) {
	mygo.Native("n7car").On("command", func(data []byte) {
		var e struct {
			Name     string `json:"name"`
			Position int64  `json:"position"`
		}
		if json.Unmarshal(data, &e) == nil {
			mygo.RunOnMain(func() { fn(e.Name, time.Duration(e.Position)*time.Millisecond) })
		}
	})
}

// InstallAPK triggers the Android system PackageInstaller for apkPath.
func InstallAPK(ctx context.Context, apkPath string) (needsPermission bool, err error) {
	var res struct {
		NeedsPermission bool `json:"needsPermission"`
	}
	err = Call(ctx, "installApk", map[string]any{"path": apkPath}, &res)
	return res.NeedsPermission, err
}

// ShowWebSplash displays a fullscreen WebView splash page (such as the 3D
// Galaxy Christmas Tree) on Android and returns after it finishes or the user
// taps Skip. It returns shown=false when the page fails to load or times out.
func ShowWebSplash(ctx context.Context, url string, duration time.Duration) (shown bool, err error) {
	var res struct {
		Shown bool `json:"shown"`
	}
	ms := duration.Milliseconds()
	if ms <= 0 {
		ms = 8000
	}
	err = Call(ctx, "splash", map[string]any{"url": url, "durationMs": ms}, &res)
	return res.Shown, err
}

// OnVoice registers fn to receive BYD AutoVoice commands beyond basic transport controls.
func OnVoice(fn func(method, params string)) {
	mygo.Native("n7car").On("voice", func(data []byte) {
		var e struct {
			Method string `json:"method"`
			JSON   string `json:"json"`
		}
		if json.Unmarshal(data, &e) == nil && e.Method != "" {
			mygo.RunOnMain(func() { fn(e.Method, e.JSON) })
		}
	})
}

// OnInstall registers fn to receive Android PackageInstaller completion errors or aborts.
func OnInstall(fn func(status int, message string)) {
	mygo.Native("n7car").On("install", func(data []byte) {
		var e struct {
			Status  int    `json:"status"`
			Message string `json:"message"`
		}
		if json.Unmarshal(data, &e) == nil {
			mygo.RunOnMain(func() { fn(e.Status, e.Message) })
		}
	})
}
