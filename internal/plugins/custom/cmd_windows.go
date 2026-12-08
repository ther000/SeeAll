//go:build windows

package custom

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"syscall"
)

const createNoWindow = 0x08000000

func runLocalCommand(ctx context.Context, command string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "cmd.exe", "/C", command)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
	var out bytes.Buffer
	cmd.Stdout = &limitedBuffer{buf: &out, max: maxBodyBytes}
	cmd.Stderr = &limitedBuffer{buf: &out, max: maxBodyBytes}
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("命令执行失败：%w", err)
	}
	return out.Bytes(), nil
}
