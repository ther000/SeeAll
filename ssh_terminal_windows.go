//go:build windows

package main

import (
	"errors"
	"os/exec"
	"strings"
	"syscall"
)

// sanitizeSSHTarget validates a remote SSH destination before handing it to a
// terminal process, rejecting empty strings, whitespace, or option-like values.
func sanitizeSSHTarget(target string) (string, error) {
	t := strings.TrimSpace(target)
	if t == "" {
		return "", errors.New("服务器地址为空")
	}
	if strings.HasPrefix(t, "-") || strings.ContainsAny(t, " \t\r\n\"'&|;<>`$") {
		return "", errors.New("服务器地址包含非法字符")
	}
	return t, nil
}

// openSSHTerminal opens an interactive SSH session for target in Windows
// Terminal when installed, falling back to a standalone console running ssh.
func openSSHTerminal(target string) error {
	clean, err := sanitizeSSHTarget(target)
	if err != nil {
		return err
	}
	if wt, err := exec.LookPath("wt.exe"); err == nil {
		cmd := exec.Command(wt, "new-tab", "ssh", "--", clean)
		return cmd.Start()
	}
	sshBin, err := exec.LookPath("ssh.exe")
	if err != nil {
		return errors.New("未找到 wt.exe 或 ssh.exe")
	}
	const createNewConsole = 0x00000010
	cmd := exec.Command(sshBin, "--", clean)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNewConsole}
	return cmd.Start()
}
