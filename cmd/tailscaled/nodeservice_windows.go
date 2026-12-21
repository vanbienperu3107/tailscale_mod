// Copyright (c) Tailscale Inc & contributors
// SPDX-License-Identifier: BSD-3-Clause

//go:build windows

package main

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode/utf16"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"tailscale.com/util/winutil"
)

const nodeUserRunKey = `Software\Microsoft\Windows\CurrentVersion\Run`

// nodeIsElevated: tiến trình có token admin (elevated hoặc SYSTEM).
func nodeIsElevated() bool { return winutil.IsCurrentProcessElevated() }

// nodeDaemonModeArgs: cờ --windows-mode cho daemon con, xem nodeWindowsModeArgs.
func nodeDaemonModeArgs() []string { return nodeWindowsModeArgs(nodeIsElevated()) }

func nodeServiceDir() string {
	pf := os.Getenv("ProgramFiles")
	if pf == "" {
		pf = `C:\Program Files`
	}
	return filepath.Join(pf, nodeServiceDirName)
}

func nodeServiceExePath() string { return filepath.Join(nodeServiceDir(), nodeServiceExeName) }

// nodeIsServiceExe: exe này chính là bản cài SYSTEM trong Program Files.
func nodeIsServiceExe(exe string) bool { return strings.EqualFold(exe, nodeServiceExePath()) }

// nodeServiceGuard trả true nếu launcher này phải dừng vì máy đã cài bản
// SYSTEM. Mọi bản node trên cùng máy dùng chung danh tính (machine key sinh từ
// serial phần cứng), nên chạy thêm một node nữa sẽ tranh nhau cùng một node trên
// headscale và cùng cổng SOCKS5. Bản user cũng tự gỡ autostart HKCU của mình
// để lần đăng nhập sau không chạy lại.
func nodeServiceGuard(exe string) bool {
	svc := nodeServiceExePath()
	if nodeIsServiceExe(exe) || !nodeFileExists(svc) {
		return false
	}
	log.Printf("node: máy này đã cài node chạy nền bằng SYSTEM (%s), bản %s không chạy thêm để tránh hai node trùng danh tính.", svc, exe)
	log.Printf("node: xem trạng thái: \"%s\" status    | gỡ bản SYSTEM: \"%s\" uninstall-service", exe, exe)
	nodeDeleteUserRun()
	return true
}

func nodeSetUserRun(exe string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, nodeUserRunKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(nodeUserRunValue, `"`+exe+`"`)
}

// nodeDeleteUserRun gỡ autostart HKCU (không có cũng không sao).
func nodeDeleteUserRun() {
	k, err := registry.OpenKey(registry.CURRENT_USER, nodeUserRunKey, registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	if err := k.DeleteValue(nodeUserRunValue); err == nil {
		log.Printf("node: đã gỡ autostart HKCU\\%s\\%s", nodeUserRunKey, nodeUserRunValue)
	}
}

// nodeEnsureUserAutostart: autostart cho launcher KHÔNG elevated (bản proxy
// chạy bằng quyền user). User thường không tạo được task /RL HIGHEST, nên dùng
// khóa Run của chính user. Nếu admin đã tạo task ONLOGON cũ thì giữ task đó và
// không thêm Run, để lúc đăng nhập không có hai launcher cùng lên.
func nodeEnsureUserAutostart(exe string) {
	if exec.Command("schtasks", "/Query", "/TN", nodeAutostartTaskName).Run() == nil {
		log.Printf("node: đã có task '%s' (admin tạo trước đây) — giữ nguyên, không thêm autostart HKCU", nodeAutostartTaskName)
		return
	}
	if err := nodeSetUserRun(exe); err != nil {
		log.Printf("node: không ghi được autostart HKCU\\%s (%v)", nodeUserRunKey, err)
		return
	}
	log.Printf("node: đã bật autostart khi user đăng nhập (HKCU\\%s\\%s) trỏ %s", nodeUserRunKey, nodeUserRunValue, exe)
}

// nodeRelaunchElevated chạy lại exe với verb đã cho qua UAC ("runas") trong
// cửa sổ mới, kèm --pause để cửa sổ admin giữ lại cho đọc kết quả.
func nodeRelaunchElevated(exe, verb string) {
	log.Printf("node: %s cần quyền Administrator, đang xin quyền (UAC)...", verb)
	err := windows.ShellExecute(0, windows.StringToUTF16Ptr("runas"), windows.StringToUTF16Ptr(exe),
		windows.StringToUTF16Ptr(verb+" --pause"), windows.StringToUTF16Ptr(filepath.Dir(exe)), windows.SW_SHOWNORMAL)
	if err != nil {
		log.Fatalf("node: không xin được quyền Administrator: %v", err)
	}
	log.Printf("node: đã mở cửa sổ Administrator, xem kết quả ở cửa sổ đó.")
}

func nodePauseIfAsked(args []string) {
	for _, a := range args {
		if a == "--pause" {
			fmt.Print("\nNhan Enter de dong cua so...")
			_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
			return
		}
	}
}

// nodeInstallService: `<exe> install-service`. Cần admin MỘT lần; sau đó node
// chạy bằng SYSTEM từ lúc bật máy, user thường không bao giờ thấy UAC.
func nodeInstallService(args []string) {
	exe, err := os.Executable()
	if err != nil {
		log.Fatalf("install-service: cannot find own path: %v", err)
	}
	if !nodeIsElevated() {
		nodeRelaunchElevated(exe, "install-service")
		return
	}
	defer nodePauseIfAsked(args)
	if err := nodeDoInstallService(exe); err != nil {
		log.Printf("install-service: LỖI: %v", err)
		return
	}
}

func nodeDoInstallService(exe string) error {
	dir := nodeServiceDir()
	dst := nodeServiceExePath()
	srcDir := filepath.Dir(exe)

	// Dừng mọi node đang chạy (bản SYSTEM cũ, bản user của mọi user, tailscaled
	// gốc) trước khi chép đè exe và state.
	_ = exec.Command("schtasks", "/End", "/TN", nodeServiceTaskName).Run()
	_ = exec.Command("taskkill", "/F", "/IM", nodeServiceExeName, "/FI", fmt.Sprintf("PID ne %d", os.Getpid())).Run()
	nodeKillConflicting()

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("tạo %s: %w", dir, err)
	}
	if !nodeIsServiceExe(exe) {
		if err := nodeCopyFile(exe, dst); err != nil {
			return fmt.Errorf("chép exe vào %s: %w", dst, err)
		}
		log.Printf("node: đã chép %s -> %s", exe, dst)
		// Cấu hình và state đi kèm: chỉ chép khi đích chưa có, để cài lại bằng
		// exe mới không đè cấu hình đã sửa trong Program Files.
		for _, name := range []string{"node.conf", "proxy.conf", "node.xml"} {
			s, d := filepath.Join(srcDir, name), filepath.Join(dir, name)
			if nodeFileExists(s) && !nodeFileExists(d) {
				if err := nodeCopyFile(s, d); err != nil {
					return fmt.Errorf("chép %s: %w", name, err)
				}
				log.Printf("node: đã chép %s", name)
			}
		}
		if s, d := filepath.Join(srcDir, "state"), filepath.Join(dir, "state"); nodeFileExists(s) && !nodeFileExists(d) {
			if err := nodeCopyDir(s, d, "logs"); err != nil {
				return fmt.Errorf("chép state: %w", err)
			}
			log.Printf("node: đã chép state (giữ đăng nhập) từ %s", s)
		}
	}

	xmlPath := filepath.Join(os.TempDir(), "tailscale-node-service.xml")
	if err := os.WriteFile(xmlPath, nodeUTF16LE(nodeServiceTaskXML(dst, dir)), 0o600); err != nil {
		return fmt.Errorf("ghi task XML: %w", err)
	}
	defer os.Remove(xmlPath)
	out, err := exec.Command("schtasks", "/Create", "/TN", nodeServiceTaskName, "/XML", xmlPath, "/F").CombinedOutput()
	if err != nil {
		return fmt.Errorf("tạo task %s: %v: %s", nodeServiceTaskName, err, strings.TrimSpace(string(out)))
	}
	log.Printf("node: đã tạo task '%s' (SYSTEM, chạy lúc bật máy) trỏ %s", nodeServiceTaskName, dst)

	// Gỡ autostart kiểu cũ để không có launcher thứ hai lên lúc đăng nhập. HKCU
	// của user thường (không phải admin đang cài) do chính bản user tự gỡ khi
	// thấy bản SYSTEM (nodeServiceGuard).
	if exec.Command("schtasks", "/Delete", "/TN", nodeAutostartTaskName, "/F").Run() == nil {
		log.Printf("node: đã gỡ task ONLOGON cũ '%s'", nodeAutostartTaskName)
	}
	nodeDeleteUserRun()

	if out, err := exec.Command("schtasks", "/Run", "/TN", nodeServiceTaskName).CombinedOutput(); err != nil {
		return fmt.Errorf("chạy task %s: %v: %s", nodeServiceTaskName, err, strings.TrimSpace(string(out)))
	}
	log.Printf("node: XONG. Node đang chạy nền bằng SYSTEM. Log: %s", filepath.Join(dir, "state", "logs"))
	log.Printf("node: user thường xem trạng thái bằng: \"%s\" status", dst)
	return nil
}

// nodeUninstallService: `<exe> uninstall-service`. Dừng và gỡ task SYSTEM, xóa
// exe trong Program Files. Giữ cấu hình và state (xóa thư mục để reset hẳn).
func nodeUninstallService(args []string) {
	exe, err := os.Executable()
	if err != nil {
		log.Fatalf("uninstall-service: cannot find own path: %v", err)
	}
	if !nodeIsElevated() {
		nodeRelaunchElevated(exe, "uninstall-service")
		return
	}
	defer nodePauseIfAsked(args)
	_ = exec.Command("schtasks", "/End", "/TN", nodeServiceTaskName).Run()
	if out, err := exec.Command("schtasks", "/Delete", "/TN", nodeServiceTaskName, "/F").CombinedOutput(); err != nil {
		log.Printf("uninstall-service: không xóa được task %s (%v): %s", nodeServiceTaskName, err, strings.TrimSpace(string(out)))
	} else {
		log.Printf("node: đã xóa task '%s'", nodeServiceTaskName)
	}
	_ = exec.Command("taskkill", "/F", "/IM", nodeServiceExeName, "/FI", fmt.Sprintf("PID ne %d", os.Getpid())).Run()
	_ = exec.Command("taskkill", "/IM", "tailscaled.exe", "/F").Run()
	for _, p := range []string{nodeServiceExePath(), nodeServiceExePath() + ".old"} {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			log.Printf("uninstall-service: LỖI: không xóa được %s: %v", p, err)
		}
	}
	log.Printf("node: đã gỡ bản SYSTEM. Cấu hình/state vẫn ở %s (xóa thư mục để reset hẳn).", nodeServiceDir())
}

func nodeUTF16LE(s string) []byte {
	u := utf16.Encode([]rune(s))
	b := make([]byte, 2+2*len(u))
	binary.LittleEndian.PutUint16(b, 0xFEFF)
	for i, c := range u {
		binary.LittleEndian.PutUint16(b[2+2*i:], c)
	}
	return b
}

func nodeCopyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// nodeCopyDir chép cây thư mục src sang dst, bỏ qua thư mục con tên skip.
func nodeCopyDir(src, dst, skip string) error {
	return filepath.Walk(src, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		if fi.IsDir() && strings.EqualFold(rel, skip) {
			return filepath.SkipDir
		}
		target := filepath.Join(dst, rel)
		if fi.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		return nodeCopyFile(p, target)
	})
}
