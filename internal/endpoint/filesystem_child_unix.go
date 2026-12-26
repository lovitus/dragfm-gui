//go:build !windows

package endpoint

import "os/exec"

func configureFilesystemChild(cmd *exec.Cmd) {}
