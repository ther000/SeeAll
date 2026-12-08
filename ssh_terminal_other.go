//go:build !windows

package main

import "errors"

func openSSHTerminal(string) error {
	return errors.New("当前平台不支持一键打开 SSH 终端")
}
