//go:build !linux && !android

package risk

import "os/exec"

func prepareProcess(cmd *exec.Cmd) {}
