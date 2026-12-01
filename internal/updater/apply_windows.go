//go:build windows

package updater

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
)

const (
	createNewProcessGroup = 0x00000200
	detachedProcess       = 0x00000008
)

func platformApplyCapability(installerURL string) (bool, string) {
	if installerURL == "" {
		return false, "O instalador NSIS desta Release ainda não foi publicado. Baixe pela página da Release."
	}
	return true, ""
}

func isPlatformInstallerAsset(lowerName string) bool {
	if !strings.HasSuffix(lowerName, ".exe") {
		return false
	}
	if strings.Contains(lowerName, "arm64") && runtime.GOARCH == "amd64" {
		return false
	}
	if strings.Contains(lowerName, "amd64") && runtime.GOARCH == "arm64" {
		return false
	}
	return strings.Contains(lowerName, "installer") || strings.Contains(lowerName, "setup")
}

func prepareDownloadTarget(instName string) (string, func(), error) {
	folder, err := os.MkdirTemp("", "pokemngr-update-*")
	if err != nil {
		return "", nil, fmt.Errorf("criar pasta temporária: %w", err)
	}
	safeName := filepath.Base(instName)
	if safeName == "" || safeName == "." || !strings.HasSuffix(strings.ToLower(safeName), ".exe") {
		safeName = "poke-mngr-installer.exe"
	}
	return filepath.Join(folder, safeName), func() { _ = os.RemoveAll(folder) }, nil
}

// applyDownloadedUpdate starts the NSIS installer silently (/S) in a detached process
// so PokeMngr can exit immediately and let the installer replace the executable cleanly.
func applyDownloadedUpdate(installerPath string) error {
	cmd := exec.Command(installerPath, "/S")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: createNewProcessGroup | detachedProcess,
		HideWindow:    true,
	}
	return cmd.Start()
}
