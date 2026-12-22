// Copyright (c) Tailscale Inc & contributors
// SPDX-License-Identifier: BSD-3-Clause

// Hai cách để node chạy trên máy Windows mà user KHÔNG có quyền admin:
//
//  1. Chạy bằng quyền user (mặc định của bản proxy): exe mang manifest
//     asInvoker nên không hỏi UAC. Daemon không tạo được pipe điều khiển dưới
//     \\.\pipe\ProtectedPrefix\Administrators (chỉ admin tạo được), nên khi
//     tiến trình không elevated, launcher chạy daemon với --windows-mode=dev:
//     pipe riêng cho user (\\.\pipe\tailscale-<SID>), CLI tự tìm ra. Autostart
//     là khóa HKCU\...\Run của user (user thường ghi được), không cần task.
//
//  2. `<exe> install-service [thư_mục] [tên_file.exe]` (admin MỘT lần): chép
//     exe vào Program Files (mặc định) hoặc thư mục/tên do admin chọn, rồi tạo
//     task chạy bằng SYSTEM lúc bật máy. Từ đó node chạy trước khi đăng nhập,
//     user không bao giờ thấy UAC. "Đã cài" được đánh dấu ở registry HKLM (chỉ
//     admin ghi được), không phụ thuộc đường dẫn/tên cố định, nên tự chọn tên
//     và thư mục không làm mất khả năng nhận ra "máy này đã có bản SYSTEM".
//     Dù chọn thư mục nào, nó phải là nơi user thường không ghi được — nếu
//     không, user thay exe là chạy được code bằng quyền SYSTEM.

package main

import (
	"encoding/xml"
	"strings"
)

const (
	// nodeServiceTaskName là task SYSTEM do `install-service` tạo. Khác tên với
	// task ONLOGON cũ (nodeAutostartTaskName) để gỡ cái này không đụng cái kia.
	nodeServiceTaskName = "TailscaleNodeService"
	// nodeServiceDirName / nodeServiceExeName: vị trí và tên MẶC ĐỊNH trong
	// %ProgramFiles% của bản cài SYSTEM, dùng khi `install-service` không được
	// cho tham số. `install-service <thư_mục> [tên_file.exe]` cho phép anh tự
	// chọn cả hai; máy nhận ra "đã cài service" qua registry
	// (nodeServiceRegKey), không phụ thuộc đường dẫn/tên cố định.
	nodeServiceDirName = "TailscaleNode"
	nodeServiceExeName = "tailscale-node.exe"
	// nodeUserRunValue là tên value trong HKCU\...\CurrentVersion\Run.
	nodeUserRunValue = "TailscaleNode"
	// nodeServiceRegKey/Value: HKLM lưu đường dẫn exe mà `install-service` vừa
	// cài — bất kể tên/thư mục do anh chọn. Chỉ admin ghi được HKLM, nên user
	// thường không tự xưng "đã cài service" để né việc chạy thêm node.
	nodeServiceRegKey   = `Software\TailscaleNode`
	nodeServiceRegValue = "ServiceExePath"
)

// nodeWindowsModeArgs trả về cờ daemon theo quyền của launcher trên Windows.
// Không elevated thì daemon không tạo được pipe mặc định (chỉ admin tạo được
// dưới ProtectedPrefix\Administrators) và chết ngay lúc khởi động; dev mode đổi
// sang pipe riêng của user. Elevated (admin hoặc SYSTEM) giữ pipe mặc định để
// CLI của user khác trên máy vẫn nối được (pipe mặc định cho phép nhóm Users).
func nodeWindowsModeArgs(elevated bool) []string {
	if elevated {
		return nil
	}
	return []string{"--windows-mode=dev"}
}

// nodeServiceTaskXML dựng định nghĩa task SYSTEM chạy exe lúc bật máy.
//
// Dùng XML thay cho cờ schtasks vì schtasks /Create không đặt được:
//   - ExecutionTimeLimit PT0S: task tạo bằng cờ mặc định bị Task Scheduler dừng
//     sau 72 giờ, node chạy nền liên tục sẽ tự tắt sau 3 ngày.
//   - Không dừng khi chạy pin, khởi động bù nếu lỡ lúc boot, tự chạy lại khi lỗi.
//
// UserId S-1-5-18 = LocalSystem (SID không phụ thuộc ngôn ngữ Windows).
func nodeServiceTaskXML(exe, dir string) string {
	esc := func(s string) string {
		var b strings.Builder
		_ = xml.EscapeText(&b, []byte(s))
		return b.String()
	}
	return `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo>
    <Description>Tailscale node (mod): chay nen bang SYSTEM tu luc bat may.</Description>
  </RegistrationInfo>
  <Triggers>
    <BootTrigger>
      <Enabled>true</Enabled>
    </BootTrigger>
  </Triggers>
  <Principals>
    <Principal id="Author">
      <UserId>S-1-5-18</UserId>
      <RunLevel>HighestAvailable</RunLevel>
    </Principal>
  </Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <AllowHardTerminate>true</AllowHardTerminate>
    <StartWhenAvailable>true</StartWhenAvailable>
    <RunOnlyIfNetworkAvailable>false</RunOnlyIfNetworkAvailable>
    <AllowStartOnDemand>true</AllowStartOnDemand>
    <Enabled>true</Enabled>
    <Hidden>false</Hidden>
    <RunOnlyIfIdle>false</RunOnlyIfIdle>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    <Priority>7</Priority>
    <RestartOnFailure>
      <Interval>PT1M</Interval>
      <Count>999</Count>
    </RestartOnFailure>
  </Settings>
  <Actions Context="Author">
    <Exec>
      <Command>` + esc(exe) + `</Command>
      <WorkingDirectory>` + esc(dir) + `</WorkingDirectory>
    </Exec>
  </Actions>
</Task>
`
}
