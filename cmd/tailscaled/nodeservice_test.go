// Copyright (c) Tailscale Inc & contributors
// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"encoding/xml"
	"slices"
	"strings"
	"testing"
)

// TestNodeWindowsModeArgs: launcher không elevated (bản proxy chạy bằng quyền
// user) PHẢI chạy daemon với --windows-mode=dev, vì user thường không tạo được
// pipe mặc định dưới ProtectedPrefix\Administrators và daemon sẽ chết ngay.
// Elevated thì KHÔNG được đổi: bản SYSTEM/admin phải giữ pipe mặc định để CLI
// của user khác trên máy còn nối vào xem trạng thái.
func TestNodeWindowsModeArgs(t *testing.T) {
	if got := nodeWindowsModeArgs(false); !slices.Contains(got, "--windows-mode=dev") {
		t.Errorf("không elevated: cần --windows-mode=dev, có %v", got)
	}
	if got := nodeWindowsModeArgs(true); len(got) != 0 {
		t.Errorf("elevated: phải giữ pipe mặc định (không thêm cờ), có %v", got)
	}
}

// TestNodeServiceTaskXML khóa các tính chất làm nên "admin cài một lần, user
// không bao giờ thấy UAC, node không tự tắt":
//   - chạy bằng SYSTEM (S-1-5-18) lúc bật máy, không phụ thuộc ai đăng nhập;
//   - ExecutionTimeLimit PT0S: mặc định Task Scheduler dừng task sau 72 giờ;
//   - đường dẫn có ký tự đặc biệt XML (&) vẫn ra XML hợp lệ, trỏ đúng exe.
func TestNodeServiceTaskXML(t *testing.T) {
	const exe = `C:\Program Files\R&D\TailscaleNode\tailscale-node.exe`
	const dir = `C:\Program Files\R&D\TailscaleNode`
	s := nodeServiceTaskXML(exe, dir)

	for _, want := range []string{"<UserId>S-1-5-18</UserId>", "<BootTrigger>", "<ExecutionTimeLimit>PT0S</ExecutionTimeLimit>"} {
		if !strings.Contains(s, want) {
			t.Errorf("task XML thiếu %s", want)
		}
	}

	// Bỏ khai báo encoding UTF-16 (file thật ghi UTF-16; ở đây parse chuỗi Go).
	body := s[strings.Index(s, "<Task"):]
	var task struct {
		Command string `xml:"Actions>Exec>Command"`
		WorkDir string `xml:"Actions>Exec>WorkingDirectory"`
	}
	if err := xml.Unmarshal([]byte(body), &task); err != nil {
		t.Fatalf("task XML không hợp lệ: %v", err)
	}
	if task.Command != exe || task.WorkDir != dir {
		t.Errorf("task trỏ sai: Command=%q WorkDir=%q", task.Command, task.WorkDir)
	}
}
