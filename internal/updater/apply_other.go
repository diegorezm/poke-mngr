//go:build !windows && !linux

package updater

import "fmt"

func platformApplyCapability(_ string) (bool, string) {
	return false, "A atualização automática está disponível no Windows e Linux (AppImage). Baixe pela página da Release."
}

func isPlatformInstallerAsset(_ string) bool {
	return false
}

func prepareDownloadTarget(_ string) (string, func(), error) {
	return "", nil, fmt.Errorf("atualização automática não suportada nesta plataforma")
}

func applyDownloadedUpdate(_ string) error {
	return fmt.Errorf("atualização automática não suportada nesta plataforma")
}
