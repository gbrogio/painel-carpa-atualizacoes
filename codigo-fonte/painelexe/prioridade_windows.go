//go:build windows

package main

import (
	"os/exec"
	"syscall"
)

// Sumatra com prioridade abaixo do normal: o PC continua respondendo enquanto imprime.
func prioridadeBaixa(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x00004000, HideWindow: true} // BELOW_NORMAL_PRIORITY_CLASS
}
