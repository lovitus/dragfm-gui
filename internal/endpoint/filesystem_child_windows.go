//go:build windows

package endpoint

import (
	"os/exec"
	"syscall"
)

func configureFilesystemChild(cmd *exec.Cmd) {
	// The production executable is linked as a GUI application. Keep its
	// read-only helper from flashing a console on directory refresh.
	const createNoWindow = 0x08000000
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}
