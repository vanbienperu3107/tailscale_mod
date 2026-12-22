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

// nodeServiceDir/nodeServiceExePath: vị trí MẶC ĐỊNH, dùng khi `install-service`
// không được cho tham số. Đường dẫn thật sự đang cài (nếu anh chọn tên/thư mục
// khác) nằm ở nodeInstalledServicePath, đọc từ registry.
func nodeServiceDir() string {
	pf := os.Getenv("ProgramFiles")
	if pf == "" {
		pf = `C:\Program Files`
	}
	return filepath.Join(pf, nodeServiceDirName)
}

func nodeServiceExePath() string { return filepath.Join(nodeServiceDir(), nodeServiceExeName) }

// nodeInstalledServicePath đọc đường dẫn exe mà `install-service` đã cài, từ
// HKLM (chỉ admin ghi được, nên user thường không tự xưng "đã cài service" để
// né guard). Trả "" nếu máy chưa cài.
func nodeInstalledServicePath() string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, nodeServiceRegKey, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, err := k.GetStringValue(nodeServiceRegValue)
	if err != nil {
		return ""
	}
	return v
}

func nodeSetInstalledServicePath(path string) error {
	k, _, err := registry.CreateKey(registry.LOCAL_MACHINE, nodeServiceRegKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(nodeServiceRegValue, path)
}

func nodeDeleteInstalledServicePath() {
	_ = registry.DeleteKey(registry.LOCAL_MACHINE, nodeServiceRegKey)
}

// nodeIsServiceExe: exe này chính là bản cài SYSTEM đã đăng ký ở registry.
func nodeIsServiceExe(exe string) bool {
	svc := nodeInstalledServicePath()
	return svc != "" && strings.EqualFold(exe, svc)
}

// nodeServiceGuard trả true nếu launcher này phải dừng vì máy đã cài bản
// SYSTEM. Mọi bản node trên cùng máy dùng chung danh tính (machine key sinh từ
// serial phần cứng), nên chạy thêm một node nữa sẽ tranh nhau cùng một node trên
// headscale và cùng cổng SOCKS5. Bản user cũng tự gỡ autostart HKCU của mình
// để lần đăng nhập sau không chạy lại.
func nodeServiceGuard(exe string) bool {
	svc := nodeInstalledServicePath()
	if svc == "" || strings.EqualFold(exe, svc) || !nodeFileExists(svc) {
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

// nodeRelaunchElevated chạy lại exe với verb và các tham số đã cho (thư mục/tên
// file anh chọn cho install-service, nếu có) qua UAC ("runas") trong cửa sổ
// mới, kèm --pause để cửa sổ admin giữ lại cho đọc kết quả.
func nodeRelaunchElevated(exe, verb string, extraArgs []string) {
	log.Printf("node: %s cần quyền Administrator, đang xin quyền (UAC)...", verb)
	parts := append([]string{verb}, extraArgs...)
	parts = append(parts, "--pause")
	for i, p := range parts {
		if strings.ContainsAny(p, ` "`) {
			parts[i] = `"` + strings.ReplaceAll(p, `"`, `""`) + `"`
		}
	}
	cmdline := strings.Join(parts, " ")
	err := windows.ShellExecute(0, windows.StringToUTF16Ptr("runas"), windows.StringToUTF16Ptr(exe),
		windows.StringToUTF16Ptr(cmdline), windows.StringToUTF16Ptr(filepath.Dir(exe)), windows.SW_SHOWNORMAL)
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

// nodeInstallServiceArgs tách tham số dòng lệnh của `install-service`:
//
//	<exe> install-service [--pause] [thư_mục_cài] [tên_file.exe]
//
// Mặc định (không cho tham số): thư mục là %ProgramFiles%\TailscaleNode, còn
// tên file GIỮ NGUYÊN tên exe anh đang chạy — đổi tên file nguồn trước khi cài
// là tên đó được dùng luôn, không cần gõ thêm gì. Cho tham số thứ nhất để tự
// chọn thư mục, tham số thứ hai để tự chọn tên file khác với exe nguồn.
// "--pause" (do nodeRelaunchElevated thêm vào khi tự xin UAC) được lọc ra
// trước, không tính là tham số vị trí.
func nodeInstallServiceArgs(args []string, origExeName string) (dir, name string) {
	dir, name = nodeServiceDir(), origExeName
	if name == "" {
		name = nodeServiceExeName
	}
	var pos []string
	for _, a := range args {
		if a != "--pause" {
			pos = append(pos, a)
		}
	}
	if len(pos) >= 1 && pos[0] != "" {
		dir = pos[0]
	}
	if len(pos) >= 2 && pos[1] != "" {
		name = pos[1]
	}
	return dir, name
}

// nodeInstallService: `<exe> install-service [thư_mục] [tên_file.exe]`. Cần
// admin MỘT lần; sau đó node chạy bằng SYSTEM từ lúc bật máy, user thường
// không bao giờ thấy UAC.
func nodeInstallService(args []string) {
	exe, err := os.Executable()
	if err != nil {
		log.Fatalf("install-service: cannot find own path: %v", err)
	}
	if !nodeIsElevated() {
		nodeRelaunchElevated(exe, "install-service", args)
		return
	}
	defer nodePauseIfAsked(args)
	dir, name := nodeInstallServiceArgs(args, filepath.Base(exe))
	if err := nodeDoInstallService(exe, dir, name); err != nil {
		log.Printf("install-service: LỖI: %v", err)
		return
	}
}

func nodeDoInstallService(exe, dir, exeName string) error {
	dst := filepath.Join(dir, exeName)
	srcDir := filepath.Dir(exe)

	// Dừng mọi node đang chạy (bản SYSTEM cũ — có thể tên/thư mục khác lần cài
	// trước — bản user của mọi user, tailscaled gốc) trước khi chép đè exe và
	// state.
	_ = exec.Command("schtasks", "/End", "/TN", nodeServiceTaskName).Run()
	if old := nodeInstalledServicePath(); old != "" {
		_ = exec.Command("taskkill", "/F", "/IM", filepath.Base(old), "/FI", fmt.Sprintf("PID ne %d", os.Getpid())).Run()
	}
	_ = exec.Command("taskkill", "/F", "/IM", exeName, "/FI", fmt.Sprintf("PID ne %d", os.Getpid())).Run()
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

	if err := nodeSetInstalledServicePath(dst); err != nil {
		log.Printf("node: CẢNH BÁO: không ghi được registry đánh dấu đã cài (%v); các bản node khác trên máy này có thể không nhận ra và chạy chồng lên.", err)
	}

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
// exe đã cài (đường dẫn đọc từ registry, dù anh có đổi tên/thư mục lúc cài).
// Giữ cấu hình và state (xóa thư mục để reset hẳn).
func nodeUninstallService(args []string) {
	exe, err := os.Executable()
	if err != nil {
		log.Fatalf("uninstall-service: cannot find own path: %v", err)
	}
	if !nodeIsElevated() {
		nodeRelaunchElevated(exe, "uninstall-service", args)
		return
	}
	defer nodePauseIfAsked(args)
	svc := nodeInstalledServicePath()
	if svc == "" {
		svc = nodeServiceExePath() // chưa có registry (bản cũ): thử vị trí mặc định
	}
	_ = exec.Command("schtasks", "/End", "/TN", nodeServiceTaskName).Run()
	if out, err := exec.Command("schtasks", "/Delete", "/TN", nodeServiceTaskName, "/F").CombinedOutput(); err != nil {
		log.Printf("uninstall-service: không xóa được task %s (%v): %s", nodeServiceTaskName, err, strings.TrimSpace(string(out)))
	} else {
		log.Printf("node: đã xóa task '%s'", nodeServiceTaskName)
	}
	_ = exec.Command("taskkill", "/F", "/IM", filepath.Base(svc), "/FI", fmt.Sprintf("PID ne %d", os.Getpid())).Run()
	_ = exec.Command("taskkill", "/IM", "tailscaled.exe", "/F").Run()
	for _, p := range []string{svc, svc + ".old"} {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			log.Printf("uninstall-service: LỖI: không xóa được %s: %v", p, err)
		}
	}
	nodeDeleteInstalledServicePath()
	log.Printf("node: đã gỡ bản SYSTEM. Cấu hình/state vẫn ở %s (xóa thư mục để reset hẳn).", filepath.Dir(svc))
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
