//go:build !windows

package gitrepo

import "os/exec"

func attachToJob(cmd *exec.Cmd) {}
