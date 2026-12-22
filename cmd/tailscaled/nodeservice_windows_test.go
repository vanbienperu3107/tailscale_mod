// Copyright (c) Tailscale Inc & contributors
// SPDX-License-Identifier: BSD-3-Clause

//go:build windows

package main

import "testing"

// TestNodeInstallServiceArgs khóa cách `install-service` chọn thư mục/tên file
// cài, vì anh Thanh muốn tự đặt cả hai thay vì bị ép về tên cố định.
func TestNodeInstallServiceArgs(t *testing.T) {
	cases := []struct {
		name        string
		args        []string
		origExeName string
		wantDir     string
		wantName    string
	}{
		{
			name:        "không cho gì: giữ tên exe gốc, thư mục mặc định",
			args:        nil,
			origExeName: "Anydesk.exe",
			wantDir:     nodeServiceDir(),
			wantName:    "Anydesk.exe",
		},
		{
			name:        "chỉ cho thư mục: vẫn giữ tên exe gốc",
			args:        []string{`C:\Apps\MyNode`},
			origExeName: "Anydesk.exe",
			wantDir:     `C:\Apps\MyNode`,
			wantName:    "Anydesk.exe",
		},
		{
			name:        "cho cả thư mục và tên: dùng đúng cả hai, không phải tên mặc định",
			args:        []string{`C:\Apps\MyNode`, "mynode.exe"},
			origExeName: "Anydesk.exe",
			wantDir:     `C:\Apps\MyNode`,
			wantName:    "mynode.exe",
		},
		{
			name:        "--pause (từ UAC relaunch) không tính là tham số vị trí",
			args:        []string{`C:\Apps\MyNode`, "mynode.exe", "--pause"},
			origExeName: "Anydesk.exe",
			wantDir:     `C:\Apps\MyNode`,
			wantName:    "mynode.exe",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir, name := nodeInstallServiceArgs(tc.args, tc.origExeName)
			if dir != tc.wantDir || name != tc.wantName {
				t.Errorf("nodeInstallServiceArgs(%v, %q) = (%q, %q), want (%q, %q)",
					tc.args, tc.origExeName, dir, name, tc.wantDir, tc.wantName)
			}
		})
	}
}
