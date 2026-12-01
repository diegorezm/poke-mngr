//go:build linux

package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLinuxAppImageAtomicUpdateAndSHA256(t *testing.T) {
	dir := t.TempDir()
	appImgPath := filepath.Join(dir, "poke-mngr-x86_64.AppImage")
	original := []byte("old-appimage-v1")
	if err := os.WriteFile(appImgPath, original, 0o755); err != nil {
		t.Fatalf("write fake AppImage: %v", err)
	}
	t.Setenv("APPIMAGE", appImgPath)

	newPayload := []byte("new-appimage-v2-verified")
	sum := sha256.Sum256(newPayload)
	validSHA := hex.EncodeToString(sum[:])
	wrongSHA := strings.Repeat("a", 64)

	serveChecksum := false
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/test/poke-mngr/releases/latest":
			digest := "sha256:" + wrongSHA
			if serveChecksum {
				digest = "" // force fallback to SHA256SUMS.txt
			}
			_ = json.NewEncoder(w).Encode(releasePayload{
				TagName: "v2.0.0",
				HTMLURL: srv.URL + "/releases/tag/v2.0.0",
				Assets: []releaseAsset{
					{
						Name:               "poke-mngr-x86_64.AppImage",
						BrowserDownloadURL: srv.URL + "/releases/download/v2.0.0/poke-mngr-x86_64.AppImage",
						Digest:             digest,
					},
					{
						Name:               "SHA256SUMS.txt",
						BrowserDownloadURL: srv.URL + "/releases/download/v2.0.0/SHA256SUMS.txt",
					},
				},
			})
		case "/releases/download/v2.0.0/SHA256SUMS.txt":
			_, _ = fmt.Fprintf(w, "%s  poke-mngr-x86_64.AppImage\n", validSHA)
		case "/releases/download/v2.0.0/poke-mngr-x86_64.AppImage":
			_, _ = w.Write(newPayload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	var relaunched string
	prevHook := relaunchHook
	relaunchHook = func(p string) error {
		relaunched = p
		return nil
	}
	t.Cleanup(func() { relaunchHook = prevHook })

	u := &Updater{
		repo:         "test/poke-mngr",
		apiBase:      srv.URL,
		downloadBase: srv.URL + "/releases/download/",
		current:      "1.3.0",
		enabled:      true,
		httpCli:      srv.Client(),
		exitFn:       func(int) {},
	}

	// 1. Mismatching SHA-256 must abort and leave original AppImage intact.
	st := u.Check(context.Background())
	if !st.CanApply {
		t.Fatalf("expected CanApply=true with writable APPIMAGE, got %+v", st)
	}
	if _, err := u.Apply(context.Background()); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("expected SHA-256 mismatch error, got %v", err)
	}
	gotOld, _ := os.ReadFile(appImgPath)
	if string(gotOld) != string(original) {
		t.Fatalf("AppImage was modified on failed SHA-256 check")
	}

	// 2. Valid SHA-256 (resolved via SHA256SUMS.txt) atomically replaces AppImage & triggers relaunch.
	serveChecksum = true
	_ = u.Check(context.Background())
	res, err := u.Apply(context.Background())
	if err != nil || !res.OK || !res.Restarting {
		t.Fatalf("expected successful atomic update, got res=%+v err=%v", res, err)
	}
	gotNew, err := os.ReadFile(appImgPath)
	if err != nil || string(gotNew) != string(newPayload) {
		t.Fatalf("expected updated AppImage contents, got %q (err=%v)", string(gotNew), err)
	}
	info, err := os.Stat(appImgPath)
	if err != nil || info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("expected executable permissions on updated AppImage, got %v", info.Mode())
	}
	if relaunched != appImgPath {
		t.Fatalf("expected relaunchHook called with %q, got %q", appImgPath, relaunched)
	}

	// Ensure no temporary files left behind.
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("expected only AppImage in dir after atomic rename, found %d entries", len(entries))
	}
}

func TestCleanAppImageEnvStripsOldMount(t *testing.T) {
	env := []string{
		"HOME=/home/diego",
		"APPIMAGE=/home/diego/.local/bin/poke-mngr-x86_64.AppImage",
		"APPDIR=/tmp/.mount_poke-mOLD",
		"LD_LIBRARY_PATH=/tmp/.mount_poke-mOLD/usr/lib:/usr/local/lib",
		"PATH=/tmp/.mount_poke-mOLD/usr/bin:/usr/bin",
		"GTK_PATH=/tmp/.mount_poke-mOLD/usr/lib/gtk-4.0",
	}
	cleaned := cleanAppImageEnv(env)
	joined := strings.Join(cleaned, "\n")
	if strings.Contains(joined, ".mount_poke-mOLD") || strings.Contains(joined, "APPIMAGE=") {
		t.Fatalf("expected old AppImage mount stripped, got:\n%s", joined)
	}
	if !strings.Contains(joined, "LD_LIBRARY_PATH=/usr/local/lib") || !strings.Contains(joined, "PATH=/usr/bin") {
		t.Fatalf("expected non-AppImage entries preserved, got:\n%s", joined)
	}
}
