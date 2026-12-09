//go:build !windows

package keepawake

import (
	"log"
	"os/exec"
	"runtime"
)

func acquirePlatform() func() {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		if path, err := exec.LookPath("caffeinate"); err == nil {
			cmd = exec.Command(path, "-i")
		}
	case "linux":
		if path, err := exec.LookPath("systemd-inhibit"); err == nil {
			cmd = exec.Command(path,
				"--what=idle:sleep",
				"--who=PokeMngr",
				"--why=Farming active PokéIdle accounts",
				"cat",
			)
		}
	}
	if cmd == nil {
		return nil
	}
	// Keep stdin open so `cat` stays alive until we close it / kill the process.
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		log.Printf("[keepawake] falha ao iniciar inibidor: %v", err)
		return nil
	}
	return func() {
		_ = stdin.Close()
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	}
}
