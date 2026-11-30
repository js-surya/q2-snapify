package main

import (
	"os/exec"
	"syscall"
)

func audioProcessOptions(command *exec.Cmd) {
	// Stop Streaming Services can SIGKILL the adapter. Do not leave a sink
	// holding Bluetooth or the DAC after its controlling process has gone.
	command.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
}
