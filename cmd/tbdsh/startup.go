package main

import (
	"context"
	"os"
	"path/filepath"
)

func (sh *shell) runStartupFiles(ctx context.Context) {
	dir := configDir()
	if sh.noConfig || dir == "" {
		return
	}
	names := []string{"config.rsh"}
	if sh.login {
		names = []string{"login.rsh", "config.rsh"}
	}
	for _, name := range names {
		if src, err := os.ReadFile(filepath.Join(dir, name)); err == nil {
			sh.executeWithoutStats(ctx, string(src))
		}
	}
}

func configDir() string {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "tbdsh")
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".config", "tbdsh")
}
