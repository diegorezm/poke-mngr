//go:build linux

package updater

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

// relaunchHook is overridden in unit tests so tests can verify atomic swap
// without spawning an external process.
var relaunchHook func(appImagePath string) error

func linuxAppImagePath() string {
	raw := strings.TrimSpace(os.Getenv("APPIMAGE"))
	if raw == "" {
		return ""
	}
	resolved, err := filepath.EvalSymlinks(raw)
	if err == nil && resolved != "" {
		return resolved
	}
	return filepath.Clean(raw)
}

func isPathWritable(dir string) bool {
	return syscall.Access(dir, 0x2) == nil
}

func platformApplyCapability(installerURL string) (bool, string) {
	appImg := linuxAppImagePath()
	if appImg == "" {
		return false, "Auto-update no Linux requer execução via AppImage. Baixe pela página da Release."
	}
	if installerURL == "" {
		return false, "O AppImage desta Release ainda não foi publicado. Baixe pela página da Release."
	}
	if !isPathWritable(filepath.Dir(appImg)) {
		return false, "Sem permissão de escrita na pasta do AppImage. Baixe pela página da Release."
	}
	return true, ""
}

func isPlatformInstallerAsset(lowerName string) bool {
	if !strings.HasSuffix(lowerName, ".appimage") {
		return false
	}
	if runtime.GOARCH == "amd64" && (strings.Contains(lowerName, "arm64") || strings.Contains(lowerName, "aarch64")) {
		return false
	}
	if runtime.GOARCH == "arm64" && (strings.Contains(lowerName, "amd64") || strings.Contains(lowerName, "x86_64") || strings.Contains(lowerName, "x64")) {
		return false
	}
	return true
}

func prepareDownloadTarget(_ string) (string, func(), error) {
	appImg := linuxAppImagePath()
	if appImg == "" {
		return "", nil, fmt.Errorf("variável APPIMAGE ausente")
	}
	dir := filepath.Dir(appImg)
	f, err := os.CreateTemp(dir, ".poke-mngr-update-*.AppImage.tmp")
	if err != nil {
		return "", nil, fmt.Errorf("criar arquivo temporário na pasta do AppImage: %w", err)
	}
	tmpPath := f.Name()
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", nil, err
	}
	return tmpPath, func() { _ = os.Remove(tmpPath) }, nil
}

// applyDownloadedUpdate atomically replaces the running AppImage and starts a
// detached relauncher that waits for the current PID to exit before exec'ing it.
func applyDownloadedUpdate(tmpPath string) error {
	appImg := linuxAppImagePath()
	if appImg == "" {
		return fmt.Errorf("variável APPIMAGE ausente")
	}

	mode := os.FileMode(0o755)
	if info, err := os.Stat(appImg); err == nil {
		mode = info.Mode().Perm() | 0o111
	}
	if err := os.Chmod(tmpPath, mode); err != nil {
		return fmt.Errorf("ajustar permissões do novo AppImage: %w", err)
	}
	if err := os.Rename(tmpPath, appImg); err != nil {
		return fmt.Errorf("substituir AppImage: %w", err)
	}

	if relaunchHook != nil {
		return relaunchHook(appImg)
	}
	return spawnDetachedAppImage(appImg)
}

func spawnDetachedAppImage(appImg string) error {
	// Wait until the current process exits so Wails SingleInstance lock is released,
	// then launch the updated AppImage with a clean environment (without old $APPDIR paths).
	const script = `pid="$1"; app="$2"; i=0; while kill -0 "$pid" 2>/dev/null && [ "$i" -lt 100 ]; do sleep 0.15; i=$((i+1)); done; exec "$app" >/dev/null 2>&1`
	cmd := exec.Command("/bin/sh", "-c", script, "poke-mngr-updater", strconv.Itoa(os.Getpid()), appImg)
	cmd.Env = cleanAppImageEnv(os.Environ())
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setsid: true,
	}
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	return cmd.Start()
}

// cleanAppImageEnv strips AppImage FUSE mount variables from the current process
// so the newly launched AppImage starts cleanly without referencing the exiting mount.
func cleanAppImageEnv(env []string) []string {
	var appDir string
	for _, kv := range env {
		if strings.HasPrefix(kv, "APPDIR=") {
			appDir = strings.TrimPrefix(kv, "APPDIR=")
			break
		}
	}

	dropKeys := map[string]bool{
		"APPIMAGE": true,
		"APPDIR":   true,
		"ARGV0":    true,
		"OWD":      true,
	}

	out := make([]string, 0, len(env))
	for _, kv := range env {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || dropKeys[k] {
			continue
		}
		if appDir != "" && strings.Contains(v, appDir) {
			if strings.Contains(v, ":") {
				parts := strings.Split(v, ":")
				kept := make([]string, 0, len(parts))
				for _, p := range parts {
					if p != "" && !strings.Contains(p, appDir) {
						kept = append(kept, p)
					}
				}
				if len(kept) == 0 {
					continue
				}
				out = append(out, k+"="+strings.Join(kept, ":"))
				continue
			}
			continue
		}
		out = append(out, kv)
	}
	return out
}
