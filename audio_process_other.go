//go:build !linux

package main

import "os/exec"

func audioProcessOptions(command *exec.Cmd) {}
