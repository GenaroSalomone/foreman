package main

// `hw handle <name>...` (cmd_handle, bin/hw:553): present or absent, for each
// name, and nothing else. It asks the Keychain for the item's attributes and
// never for its value.

import (
	"os"
	"os/exec"
	"os/user"
	"runtime"
	"strings"
)

func (a *app) keychainAvailable() bool {
	if a.getenv("HW_NO_KEYCHAIN") == "1" {
		return false
	}
	_, err := exec.LookPath("security")
	return err == nil
}

func unameS() string {
	if out, err := exec.Command("uname", "-s").Output(); err == nil {
		return strings.TrimRight(string(out), "\n")
	}
	switch runtime.GOOS {
	case "darwin":
		return "Darwin"
	case "linux":
		return "Linux"
	}
	return runtime.GOOS
}

func handleExists(h string) bool {
	cmd := exec.Command("security", "find-generic-password", "-s", h)
	cmd.Env = childEnv()
	cmd.Stdout, cmd.Stderr = nil, nil
	return cmd.Run() == nil
}

func whoami() string {
	if u := os.Getenv("USER"); u != "" {
		return u
	}
	if out, err := exec.Command("id", "-un").Output(); err == nil {
		return strings.TrimRight(string(out), "\n")
	}
	if u, err := user.Current(); err == nil {
		return u.Username
	}
	return ""
}
