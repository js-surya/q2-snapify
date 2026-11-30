package main

import (
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"syscall"
	"time"
)

// Firmware can kill the adapter without giving its context time to shut down.
func catalogProcessOptions(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL, Setpgid: true}
	command.Cancel = func() error { return syscall.Kill(-command.Process.Pid, syscall.SIGTERM) }
	command.WaitDelay = time.Second
	if os.Geteuid() != 0 {
		return
	}
	// Normal firmware launches use the card-app user. Also handle a developer
	// starting the adapter as root: its helper must use the Setup app's identity
	// so that Setup can connect to the helper's browse socket.
	info, err := os.Lstat(appSocket)
	if err != nil || info.Mode()&os.ModeSocket == 0 {
		info, err = os.Stat("/mnt/mmc/.snapify")
	}
	if err != nil {
		return
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid == 0 {
		return
	}
	credential := &syscall.Credential{Uid: stat.Uid, Gid: stat.Gid}
	if owner, err := user.LookupId(strconv.FormatUint(uint64(stat.Uid), 10)); err == nil {
		if groups, err := owner.GroupIds(); err == nil {
			for _, group := range groups {
				if gid, err := strconv.ParseUint(group, 10, 32); err == nil {
					credential.Groups = append(credential.Groups, uint32(gid))
				}
			}
		}
	}
	command.SysProcAttr.Credential = credential
}
