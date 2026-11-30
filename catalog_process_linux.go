package main

import (
	"os/exec"
	"syscall"
)

// Firmware can kill the adapter without giving its context time to shut down.
func catalogProcessOptions(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
}
