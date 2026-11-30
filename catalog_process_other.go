//go:build !linux

package main

import "os/exec"

func catalogProcessOptions(command *exec.Cmd) {}
