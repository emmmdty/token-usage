package cmd

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func platformBinaryName() string {
	name := "token-usage_" + runtime.GOOS + "_" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return name
}

func releaseWithAssets(names ...string) *githubRelease {
	r := &githubRelease{TagName: "v1.0.0"}
	for _, name := range names {
		r.Assets = append(r.Assets, struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		}{Name: name, BrowserDownloadURL: "https://example.com/" + name})
	}
	return r
}

// The updater installs raw binaries directly; a tar.gz asset must not be
// accepted as if it were an executable.
func TestGetBinaryURLDoesNotFallBackToArchive(t *testing.T) {
	name := platformBinaryName()
	r := releaseWithAssets(name + ".tar.gz")
	if _, err := getBinaryURL(r); err == nil {
		t.Fatal("expected an error when the raw binary asset is missing")
	}
}

func TestGetBinaryURLSelectsPlatformBinary(t *testing.T) {
	name := platformBinaryName()
	r := releaseWithAssets(name, name+".tar.gz")
	got, err := getBinaryURL(r)
	if err != nil {
		t.Fatal(err)
	}
	if got != "https://example.com/"+name {
		t.Errorf("binary URL = %q", got)
	}
}

func TestDownloadChecksum(t *testing.T) {
	sum := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(sum + "  token-usage_linux_amd64\n" +
			"ffff  token-usage_darwin_arm64\n"))
	}))
	defer srv.Close()

	got, err := downloadChecksum(srv.URL, "token-usage_linux_amd64")
	if err != nil {
		t.Fatal(err)
	}
	if got != sum {
		t.Errorf("checksum = %q, want %q", got, sum)
	}
	if _, err := downloadChecksum(srv.URL, "missing"); err == nil {
		t.Error("expected an error for a missing checksum entry")
	}
}

func TestFileSHA256(t *testing.T) {
	path := filepath.Join(t.TempDir(), "payload")
	if err := os.WriteFile(path, []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := fileSHA256(path)
	if err != nil {
		t.Fatal(err)
	}
	want := "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
	if got != want {
		t.Errorf("sha256 = %q, want %q", got, want)
	}
}
