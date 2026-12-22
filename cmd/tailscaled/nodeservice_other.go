// Copyright (c) Tailscale Inc & contributors
// SPDX-License-Identifier: BSD-3-Clause

//go:build !windows

package main

import (
	"log"
	"runtime"
)

// Bản user/SYSTEM ở nodeservice.go chỉ có trên Windows; các OS khác giữ
// nguyên cách autostart riêng (LaunchDaemon, systemd --user).

func nodeIsElevated() bool           { return false }
func nodeDaemonModeArgs() []string   { return nil }
func nodeIsServiceExe(string) bool   { return false }
func nodeServiceGuard(string) bool   { return false }
func nodeEnsureUserAutostart(string) {}
func nodeSetUserRun(string) error    { return nil }
func nodeDeleteUserRun()             {}
func nodeInstallService(args []string) {
	log.Printf("node: install-service chỉ có trên Windows (đang chạy %s); dùng `install`.", runtime.GOOS)
}
func nodeUninstallService(args []string) {
	log.Printf("node: uninstall-service chỉ có trên Windows (đang chạy %s); dùng `uninstall`.", runtime.GOOS)
}
