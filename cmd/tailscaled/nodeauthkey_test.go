// Copyright (c) Tailscale Inc & contributors
// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestNodeLoadConfigAuthKey: `authkey = ...` trong node.conf là lối thoát duy
// nhất (không cần code thêm) để một node chạy bằng SYSTEM
// (`install-service`) đăng nhập mà không cần ai mở trình duyệt — Windows
// không cho SYSTEM dùng lại đăng nhập của user đã chạy node trước đó (xem
// nodeAuthKey ở nodemode.go). Khóa dạng tham số dòng lệnh này để không bị gõ
// sai tên, và để chắc nó không rơi vào nhánh "bỏ qua" nào.
func TestNodeLoadConfigAuthKey(t *testing.T) {
	old := nodeAuthKey
	t.Cleanup(func() { nodeAuthKey = old })

	dir := t.TempDir()
	const want = "tskey-auth-abc123-def456"
	content := "login_server = https://example.test\nauthkey = " + want + "\n"
	if err := os.WriteFile(filepath.Join(dir, "node.conf"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	nodeAuthKey = ""
	nodeLoadConfig(dir)
	if nodeAuthKey != want {
		t.Errorf("nodeAuthKey = %q, want %q", nodeAuthKey, want)
	}
}

// TestNodeLoadConfigNoAuthKey: không có dòng authkey thì giữ nguyên giá trị
// cũ (không bị nodeLoadConfig âm thầm xóa về rỗng khi không có file hoặc
// dòng này), vì runNodeLauncher gọi lại nodeLoadConfig mỗi lần khởi động.
func TestNodeLoadConfigNoAuthKey(t *testing.T) {
	old := nodeAuthKey
	t.Cleanup(func() { nodeAuthKey = old })

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "node.conf"), []byte("login_server = https://example.test\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	nodeAuthKey = "giu-nguyen"
	nodeLoadConfig(dir)
	if nodeAuthKey != "giu-nguyen" {
		t.Errorf("nodeAuthKey = %q, want giu-nguyen (không bị xóa khi file không có dòng authkey)", nodeAuthKey)
	}
}
