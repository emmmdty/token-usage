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

func TestIsNewerVersionSemverPrerelease(t *testing.T) {
	cases := []struct {
		latest, current string
		want            bool
	}{
		{"1.0.0", "1.0.0-rc.1", true},
		{"1.0.0-rc.1", "1.0.0", false},
		{"1.0.0-rc.2", "1.0.0-rc.1", true},
		{"1.0.0-rc.1", "1.0.0-beta.2", true},
		{"1.0.0-beta.2", "1.0.0-rc.1", false},
		{"v1.2.0", "v1.1.9", true},
		{"1.2.0", "1.2.0", false},
	}
	for _, tc := range cases {
		if got := isNewerVersion(tc.latest, tc.current); got != tc.want {
			t.Errorf("isNewerVersion(%q, %q) = %v, want %v", tc.latest, tc.current, got, tc.want)
		}
	}
}

func TestValidateUpdateURLRejectsNonHTTPSRemote(t *testing.T) {
	if err := validateUpdateURL("https://github.com/emmmdty/token-usage/releases"); err != nil {
		t.Errorf("valid https rejected: %v", err)
	}
	if err := validateUpdateURL("http://127.0.0.1:8080/checksums.txt"); err != nil {
		t.Errorf("loopback http rejected: %v", err)
	}
	if err := validateUpdateURL("http://evil.example.com/bin"); err == nil {
		t.Error("remote http URL must be rejected")
	}
	if err := validateUpdateURL("file:///etc/passwd"); err == nil {
		t.Error("file:// URL must be rejected")
	}
}
