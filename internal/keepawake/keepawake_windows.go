//go:build windows

package keepawake

import (
	"log"
	"syscall"
)

const (
	esContinuous     = 0x80000000
	esSystemRequired = 0x00000001
)

var (
	kernel32                = syscall.NewLazyDLL("kernel32.dll")
	procSetThreadExecState  = kernel32.NewProc("SetThreadExecutionState")
)

func acquirePlatform() func() {
	if _, _, err := procSetThreadExecState.Call(uintptr(esContinuous | esSystemRequired)); err != nil && err != syscall.Errno(0) {
		log.Printf("[keepawake] aviso Windows SetThreadExecutionState: %v", err)
	}
	return func() {
		_, _, _ = procSetThreadExecState.Call(uintptr(esContinuous))
	}
}
