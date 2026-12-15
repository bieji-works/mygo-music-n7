package app

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestIsNewerCarRelease(t *testing.T) {
	tests := []struct {
		name       string
		localVer   string
		localCode  int
		remoteVer  string
		remoteCode int
		want       bool
	}{
		{"higher semver", "0.1.11", 179, "v0.1.12-n7", 180, true},
		{"same semver higher code", "0.1.11", 179, "v0.1.11-n7", 180, true},
		{"same semver equal code", "0.1.11", 179, "v0.1.11-n7", 179, false},
		{"same semver lower code", "0.1.11", 179, "v0.1.11-n7", 178, false},
		{"older semver", "0.1.12", 180, "v0.1.11-n7", 999, false},
		{"same semver unknown remote code", "0.1.11", 179, "v0.1.11-n7", 0, false},
		{"major bump", "0.1.11", 179, "v0.2.0", 0, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := isNewerCarRelease(tc.localVer, tc.localCode, tc.remoteVer, tc.remoteCode); got != tc.want {
				t.Fatalf("isNewerCarRelease(%q,%d,%q,%d) = %v, want %v", tc.localVer, tc.localCode, tc.remoteVer, tc.remoteCode, got, tc.want)
			}
		})
	}
}

func makeTestAPK(t *testing.T, withManifest bool, padBytes int) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	if withManifest {
		f, err := zw.Create("AndroidManifest.xml")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.Write([]byte("manifest"))
	}
	d, err := zw.CreateHeader(&zip.FileHeader{Name: "payload.bin", Method: zip.Store})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = d.Write(bytes.Repeat([]byte("A"), padBytes))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "test.apk")
	if err := os.WriteFile(p, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestVerifyAPKZipValidAndCorrupt(t *testing.T) {
	// Real zip >= 1MB containing AndroidManifest.xml passes.
	valid := makeTestAPK(t, true, (1<<20)+4096)
	if err := verifyAPKZip(valid); err != nil {
		t.Fatalf("verifyAPKZip(valid) failed: %v", err)
	}

	// Truncated zip fails even if large enough and starting with PK.
	b, _ := os.ReadFile(valid)
	truncated := filepath.Join(t.TempDir(), "truncated.apk")
	if err := os.WriteFile(truncated, b[:len(b)-64], 0o600); err != nil {
		t.Fatal(err)
	}
	if err := verifyAPKZip(truncated); err == nil {
		t.Fatal("verifyAPKZip accepted truncated archive")
	}

	// Zip missing AndroidManifest.xml fails.
	noManifest := makeTestAPK(t, false, (1<<20)+4096)
	if err := verifyAPKZip(noManifest); err == nil {
		t.Fatal("verifyAPKZip accepted archive without AndroidManifest.xml")
	}
}

func TestParseConfigFallbackVersion(t *testing.T) {
	cfg := `export default () => ({
  version: "0.1.16",
  android: { versionCode: 186 },
});`
	ver, code := parseConfigFallbackVersion(cfg)
	if ver != "0.1.16" || code != 186 {
		t.Fatalf("got (%q, %d), want (%q, %d)", ver, code, "0.1.16", 186)
	}
}

func TestCleanupOldUpdateAPKs(t *testing.T) {
	dir := t.TempDir()
	keep := filepath.Join(dir, "mygo-music-0.1.16-186.apk")
	oldAPK := filepath.Join(dir, "mygo-music-0.1.15-185.apk")
	oldTmp := filepath.Join(dir, "mygo-music-0.1.15-185.apk.tmp")
	other := filepath.Join(dir, "keep.txt")
	for _, p := range []string{keep, oldAPK, oldTmp, other} {
		_ = os.WriteFile(p, []byte("x"), 0o600)
	}
	cleanupOldUpdateAPKs(dir, filepath.Base(keep))
	if _, err := os.Stat(keep); err != nil {
		t.Fatal("current APK was deleted")
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatal("non-APK file was deleted")
	}
	if _, err := os.Stat(oldAPK); !os.IsNotExist(err) {
		t.Fatal("old APK was not cleaned up")
	}
	if _, err := os.Stat(oldTmp); !os.IsNotExist(err) {
		t.Fatal("old tmp APK was not cleaned up")
	}
}
