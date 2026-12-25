//go:build !windows

package main

import "os/exec"

func prioridadeBaixa(c *exec.Cmd) {}
