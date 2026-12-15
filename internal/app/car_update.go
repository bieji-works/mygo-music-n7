package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/n7car"
)

const (
	carVersionCode    = 185
	carUpdateRepo     = "benabcben/mygo-music-n7"
	disclaimerVersion = 1
)

type carUpdateState struct {
	checking           bool
	downloading        bool
	progress           float32
	downloaded         int64
	total              int64
	hasUpdate          bool
	latestVersion      string
	latestCode         int
	notes              string
	downloadURL        string
	apkPath            string
	status             string
	err                string
	dialogOpen         bool
	disclaimerOpen     bool
	disclaimerRequired bool
}

type ghRelease struct {
	TagName string `json:"tag_name"`
	Name    string `json:"name"`
	Body    string `json:"body"`
	HTMLURL string `json:"html_url"`
	Assets  []struct {
		Name               string `json:"name"`
		Size               int64  `json:"size"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

var (
	reVersionCode = regexp.MustCompile(`(?i)versionCode\s*[:=]\s*(\d+)`)
	reVersionPart = regexp.MustCompile(`\d+`)
)

func parseVersionTuple(v string) [3]int {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(strings.ToLower(v), "v")
	if idx := strings.IndexAny(v, "-+"); idx >= 0 {
		v = v[:idx]
	}
	parts := reVersionPart.FindAllString(v, 3)
	var out [3]int
	for i := 0; i < len(parts) && i < 3; i++ {
		out[i], _ = strconv.Atoi(parts[i])
	}
	return out
}

func formatVersionLabel(v string) string {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(strings.ToLower(v), "v")
	if idx := strings.IndexAny(v, "-+"); idx >= 0 {
		v = v[:idx]
	}
	if v == "" {
		return "0.0.0"
	}
	return v
}

func isNewerCarRelease(localVer string, localCode int, remoteVer string, remoteCode int) bool {
	lt := parseVersionTuple(localVer)
	rt := parseVersionTuple(remoteVer)
	for i := range 3 {
		if rt[i] != lt[i] {
			return rt[i] > lt[i]
		}
	}
	if remoteCode > 0 && localCode > 0 {
		return remoteCode > localCode
	}
	return false
}

func githubMirrorURLs(rawURL string) []string {
	if rawURL == "" {
		return nil
	}
	return []string{
		rawURL,
		"https://gh-proxy.com/" + rawURL,
		"https://ghfast.top/" + rawURL,
	}
}

func fetchBytesWithTimeout(url string, timeout time.Duration) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "MyGoMusic-Car/1.0")
	resp, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
}

func fetchLatestCarRelease() (ghRelease, int, error) {
	apiURL := "https://api.github.com/repos/" + carUpdateRepo + "/releases/latest"
	var body []byte
	var err error
	for _, u := range []string{apiURL, "https://api.github.com/repos/" + carUpdateRepo + "/releases?per_page=1"} {
		body, err = fetchBytesWithTimeout(u, 15*time.Second)
		if err == nil {
			var single ghRelease
			if strings.Contains(u, "/latest") {
				if jerr := json.Unmarshal(body, &single); jerr == nil && single.TagName != "" {
					return single, parseReleaseVersionCode(single), nil
				}
			} else {
				var list []ghRelease
				if jerr := json.Unmarshal(body, &list); jerr == nil && len(list) > 0 {
					return list[0], parseReleaseVersionCode(list[0]), nil
				}
			}
		}
	}
	if err == nil {
		err = fmt.Errorf("empty release list")
	}
	return ghRelease{}, 0, err
}

func parseReleaseVersionCode(rel ghRelease) int {
	if m := reVersionCode.FindStringSubmatch(rel.Body); len(m) == 2 {
		if code, err := strconv.Atoi(m[1]); err == nil && code > 0 {
			return code
		}
	}
	rawCfg := "https://raw.githubusercontent.com/" + carUpdateRepo + "/main/mygo.config.ts"
	for _, u := range githubMirrorURLs(rawCfg) {
		b, err := fetchBytesWithTimeout(u, 10*time.Second)
		if err != nil {
			continue
		}
		if m := reVersionCode.FindStringSubmatch(string(b)); len(m) == 2 {
			if code, err := strconv.Atoi(m[1]); err == nil && code > 0 {
				return code
			}
		}
	}
	return 0
}

func (a *app) checkCarUpdates(manual bool) {
	if a.carUpdate.checking || a.carUpdate.downloading {
		if manual && a.carUpdate.hasUpdate {
			a.carUpdate.dialogOpen = true
		}
		return
	}
	a.carUpdate.checking = true
	a.carUpdate.err = ""
	a.carUpdate.status = ""
	localVer := mygo.App.Version()
	go func() {
		rel, remoteCode, err := fetchLatestCarRelease()
		var apkURL string
		for _, asset := range rel.Assets {
			if strings.HasSuffix(strings.ToLower(asset.Name), ".apk") && asset.BrowserDownloadURL != "" {
				apkURL = asset.BrowserDownloadURL
				break
			}
		}
		a.post(func() {
			a.carUpdate.checking = false
			now := time.Now()
			a.settings.CarUpdateChecked = now
			_ = a.settings.save()
			if err != nil {
				a.carUpdate.err = err.Error()
				if manual {
					a.toast = Tf("Update check failed: %s", err.Error())
				}
				return
			}
			remoteVer := formatVersionLabel(rel.TagName)
			newer := isNewerCarRelease(localVer, carVersionCode, rel.TagName, remoteCode) && apkURL != ""
			a.carUpdate.hasUpdate = newer
			a.carUpdate.latestVersion = remoteVer
			a.carUpdate.latestCode = remoteCode
			a.carUpdate.notes = strings.TrimSpace(rel.Body)
			a.carUpdate.downloadURL = apkURL
			if newer {
				a.carUpdate.dialogOpen = true
			} else if manual {
				a.toast = T("You are on the latest version")
			}
		})
	}()
}

func (a *app) downloadAndInstallCarUpdate() {
	if a.settings.DisclaimerAccepted < disclaimerVersion {
		a.carUpdate.disclaimerOpen = true
		a.carUpdate.disclaimerRequired = true
		return
	}
	if a.carUpdate.downloading || a.carUpdate.downloadURL == "" {
		return
	}
	if a.carUpdate.apkPath != "" {
		if info, err := os.Stat(a.carUpdate.apkPath); err == nil && info.Size() > 1<<20 {
			a.launchAPKInstaller(a.carUpdate.apkPath)
			return
		}
	}
	url := a.carUpdate.downloadURL
	a.carUpdate.downloading = true
	a.carUpdate.progress = 0
	a.carUpdate.downloaded = 0
	a.carUpdate.total = 0
	a.carUpdate.err = ""
	a.carUpdate.status = T("Downloading update package…")
	go func() {
		cacheDir, err := mygo.App.Path(mygo.PathCache)
		if err != nil {
			a.post(func() {
				a.carUpdate.downloading = false
				a.carUpdate.err = err.Error()
			})
			return
		}
		upDir := filepath.Join(cacheDir, "updates")
		if err := os.MkdirAll(upDir, 0o755); err != nil {
			a.post(func() {
				a.carUpdate.downloading = false
				a.carUpdate.err = err.Error()
			})
			return
		}
		target := filepath.Join(upDir, fmt.Sprintf("mygo-music-%s-%d.apk", a.carUpdate.latestVersion, a.carUpdate.latestCode))
		tmp := target + ".tmp"

		var dlErr error
		for _, candidate := range githubMirrorURLs(url) {
			dlErr = a.streamDownloadAPK(candidate, tmp)
			if dlErr == nil {
				break
			}
			_ = os.Remove(tmp)
		}
		if dlErr != nil {
			a.post(func() {
				a.carUpdate.downloading = false
				a.carUpdate.err = dlErr.Error()
				a.carUpdate.status = ""
			})
			return
		}
		if err := verifyAPKZip(tmp); err != nil {
			_ = os.Remove(tmp)
			a.post(func() {
				a.carUpdate.downloading = false
				a.carUpdate.err = err.Error()
				a.carUpdate.status = ""
			})
			return
		}
		if err := os.Rename(tmp, target); err != nil {
			_ = os.Remove(tmp)
			a.post(func() {
				a.carUpdate.downloading = false
				a.carUpdate.err = err.Error()
				a.carUpdate.status = ""
			})
			return
		}
		a.post(func() {
			a.carUpdate.downloading = false
			a.carUpdate.progress = 1
			a.carUpdate.apkPath = target
			a.carUpdate.status = T("Download complete")
			a.launchAPKInstaller(target)
		})
	}()
}

func (a *app) streamDownloadAPK(url, dst string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "MyGoMusic-Car/1.0")
	resp, err := (&http.Client{Timeout: 10 * time.Minute}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer f.Close()

	total := resp.ContentLength
	var written int64
	buf := make([]byte, 32*1024)
	lastUI := time.Now()
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				return werr
			}
			written += int64(n)
			if time.Since(lastUI) >= 150*time.Millisecond {
				lastUI = time.Now()
				w, tot := written, total
				a.post(func() {
					a.carUpdate.downloaded = w
					a.carUpdate.total = tot
					if tot > 0 {
						a.carUpdate.progress = float32(w) / float32(tot)
					}
				})
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	return f.Close()
}

func verifyAPKZip(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.Size() < 1<<20 {
		return fmt.Errorf("downloaded file too small")
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var hdr [2]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil {
		return err
	}
	if hdr[0] != 'P' || hdr[1] != 'K' {
		return fmt.Errorf("invalid APK archive")
	}
	return nil
}

func (a *app) launchAPKInstaller(apkPath string) {
	if runtime.GOOS != "android" || !n7car.Available() {
		a.carUpdate.status = apkPath
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		needsPerm, err := n7car.InstallAPK(ctx, apkPath)
		a.post(func() {
			if err != nil {
				a.carUpdate.err = err.Error()
				a.toast = Tf("Install failed: %s", err.Error())
				return
			}
			if needsPerm {
				msg := T("Allow unknown app installs in system settings, then tap Install again")
				a.carUpdate.status = msg
				a.toast = msg
				return
			}
			msg := T("System installer launched. Confirm to finish updating.")
			a.carUpdate.status = msg
			a.toast = msg
		})
	}()
}

func (a *app) carUpdateDialog(c *ui.Context) {
	p := a.pal
	u := &a.carUpdate
	ui.DialogBase(c.Key("car-update-dialog"), &u.dialogOpen, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, 0.55))
		panel.Width(500).MaxWidthPercent(92).Padding(24).Radius(20).Gap(14).
			Background(p.surface).Border(0.5, p.rim).Shadow(0, 24, 64, -12, ui.RGBA(0, 0, 0, 0.55)).
			Transition(ui.ElementTransition{Animation: &ui.Snappy, Enter: &ui.Motion{Scale: 0.94}, Exit: &ui.Motion{Scale: 0.96}})
		ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
			kickerBadge(c, T("Software Update"), p)
			ui.Spacer(c)
			ui.Textf(c, "v%s · #%d", u.latestVersion, u.latestCode).FontSize(12.5).FontWeight(600).TextColor(p.muted).FontFeatures("tnum")
		})
		ui.Text(c, T("A New Car Edition Update is Available")).FontSize(20).FontWeight(800).LetterSpacing(-0.4)
		if u.notes != "" {
			ui.Scroll(c.Key("notes")).MaxHeight(160).Padding(12).Radius(12).Background(p.bg).Border(0.5, p.hairline).Children(func() {
				ui.Text(c, u.notes).FontSize(12.5).TextColor(p.muted).LineHeight(1.5)
			})
		}
		ui.Box(c).Padding(10, 12).Radius(10).Background(p.bg).Border(0.5, p.hairline).Children(func() {
			ui.Text(c, T("Update notice: This is an independent personal build. Installing updates is entirely voluntary and at your own risk.")).
				FontSize(11.5).TextColor(p.muted).LineHeight(1.45)
		})
		if u.downloading {
			ui.Column(c).Gap(6).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Children(func() {
					ui.Text(c, u.status).FontSize(12.5).TextColor(p.text).Grow(1)
					if u.total > 0 {
						ui.Textf(c, "%.0f%% (%.1f / %.1f MB)", u.progress*100, float64(u.downloaded)/(1<<20), float64(u.total)/(1<<20)).
							FontSize(12).FontFeatures("tnum").TextColor(p.muted)
					}
				})
				frac := max(float32(0.03), min(u.progress, 1))
				ui.Box(c).Height(6).Radius(3).Background(p.hover).Draw(func(painter *ui.Painter, r ui.Rect) {
					painter.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W * frac, H: r.H}, p.accent, 3)
				})
			})
		} else if u.status != "" {
			ui.Text(c, u.status).FontSize(12.5).TextColor(p.accent).LineHeight(1.4)
		}
		if u.err != "" {
			ui.Text(c, u.err).FontSize(12).TextColor(p.accent).LineHeight(1.4)
		}
		ui.Row(c).Gap(10).Justify(ui.End).Margin(4, 0, 0, 0).Children(func() {
			if pillButton(c.Key("later"), nil, T("Later"), p.surfaceHi, p.text).Border(0.5, p.rim).Disabled(u.downloading).Clicked() {
				u.dialogOpen = false
			}
			actionLabel := T("Download & Install")
			if u.apkPath != "" && !u.downloading {
				actionLabel = T("Install Now")
			}
			if u.downloading {
				actionLabel = T("Downloading…")
			}
			if pillButton(c.Key("install"), iconRefresh, actionLabel, p.accent, p.onAccent).Disabled(u.downloading).Clicked() {
				a.downloadAndInstallCarUpdate()
			}
		})
	})
}

func (a *app) carDisclaimerDialog(c *ui.Context) {
	p := a.pal
	u := &a.carUpdate
	ui.DialogBase(c.Key("car-disclaimer-dialog"), &u.disclaimerOpen, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, 0.65))
		panel.Width(540).MaxWidthPercent(94).Padding(24).Radius(20).Gap(12).
			Background(p.surface).Border(0.5, p.rim).Shadow(0, 24, 64, -12, ui.RGBA(0, 0, 0, 0.6)).
			Transition(ui.ElementTransition{Animation: &ui.Snappy, Enter: &ui.Motion{Scale: 0.94}, Exit: &ui.Motion{Scale: 0.96}})
		kickerBadge(c, T("Legal Disclaimer"), p)
		ui.Text(c, T("User Agreement & Disclaimer")).FontSize(20).FontWeight(800).LetterSpacing(-0.4)
		ui.Scroll(c.Key("disclaimer-body")).MaxHeight(280).Padding(14).Radius(12).Background(p.bg).Border(0.5, p.hairline).Gap(10).Children(func() {
			for i, item := range []string{
				T("1. Independent Open-Source Project: MyGo Music Car Edition is a free, open-source community port adapted for in-vehicle infotainment. It is NOT developed, authorized, sponsored, or endorsed by BYD, Denza, any automobile manufacturer, or any online music platform."),
				T("2. Driving Safety Responsibility: Strictly obey all traffic laws. The driver must NOT watch videos, read lyrics, or operate touchscreen controls while the vehicle is in motion. Operate only when parked or through voice/passenger assistance. All driving safety risks rest solely with the user."),
				T("3. Third-Party Services & Copyright: Online music plugins, QR login, lyrics lookup, and AI speech-to-lyrics services are provided by third-party endpoints or user-supplied APIs for personal study and non-commercial use only. Users must comply with applicable copyright laws and provider terms."),
				T("4. No Warranty & Risk Assumption: Provided AS-IS without any express or implied warranty. In-app software updates and permanent local file deletion are executed strictly at your own discretion and risk; the author and contributors accept no liability for system compatibility issues, data loss, or account restrictions."),
			} {
				ui.Text(c.Key(i), item).FontSize(12.5).TextColor(p.muted).LineHeight(1.55)
			}
		})
		ui.Row(c).Gap(10).Justify(ui.End).Margin(4, 0, 0, 0).Children(func() {
			if u.disclaimerRequired {
				if pillButton(c.Key("decline"), nil, T("Decline & Exit"), p.surfaceHi, p.text).Border(0.5, p.rim).Clicked() {
					mygo.App.Quit()
				}
				if pillButton(c.Key("agree"), iconCheck, T("I Understand & Agree"), p.accent, p.onAccent).Clicked() {
					a.settings.DisclaimerAccepted = disclaimerVersion
					_ = a.settings.save()
					u.disclaimerOpen = false
					u.disclaimerRequired = false
					if a.settings.autoCheckCarUpdates() {
						a.checkCarUpdates(false)
					}
				}
				return
			}
			if pillButton(c.Key("close"), nil, T("Close"), p.accent, p.onAccent).Clicked() {
				u.disclaimerOpen = false
			}
		})
	})
	if u.disclaimerRequired && a.settings.DisclaimerAccepted < disclaimerVersion && !u.disclaimerOpen {
		u.disclaimerOpen = true
	}
}

func (a *app) carUpdateStatusText() string {
	switch {
	case a.carUpdate.checking:
		return T("Checking for updates…")
	case a.carUpdate.downloading:
		return a.carUpdate.status
	case a.carUpdate.hasUpdate:
		return Tf("Update available: v%s (#%d)", a.carUpdate.latestVersion, a.carUpdate.latestCode)
	case !a.settings.CarUpdateChecked.IsZero():
		return Tf("Last checked: %s", i18n.Ago(a.settings.CarUpdateChecked, time.Now()))
	default:
		return T("Check GitHub Releases for new car edition builds")
	}
}
