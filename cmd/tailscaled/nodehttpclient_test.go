// Copyright (c) Tailscale Inc & contributors
// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tailscale.com/net/tshttpproxy"
)

// TestNodeHTTPClientUsesProxyConf khóa lý do tồn tại của nodeHTTPClient: một
// &http.Client{} trần dùng Transport mặc định, CHỈ theo HTTP_PROXY/HTTPS_PROXY
// trong biến môi trường — bỏ qua proxy.conf. Một máy chạy bằng SYSTEM
// (install-service) thường không có hai biến đó (chỉ user tự đặt mới có),
// nên các cuộc gọi của launcher (enroll, dò bản cập nhật, báo cáo số liệu)
// gọi thẳng ra ngoài và bị proxy công ty chặn, dù daemon — đọc đúng
// proxy.conf qua TS_PROXY_CONF — vẫn kết nối được bình thường.
func TestNodeHTTPClientUsesProxyConf(t *testing.T) {
	dir := t.TempDir()
	const proxyURL = "http://10.121.127.204:3128"
	conf := `{"enabled": true, "httpProxy": "` + proxyURL + `", "httpsProxy": "` + proxyURL + `"}`
	pc := filepath.Join(dir, "proxy.conf")
	if err := os.WriteFile(pc, []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}

	oldEnv, hadEnv := os.LookupEnv("TS_PROXY_CONF")
	os.Setenv("TS_PROXY_CONF", pc)
	t.Cleanup(func() {
		if hadEnv {
			os.Setenv("TS_PROXY_CONF", oldEnv)
		} else {
			os.Unsetenv("TS_PROXY_CONF")
		}
		tshttpproxy.ReloadProxyConfig()
	})
	tshttpproxy.ReloadProxyConfig() // bỏ cache từ test khác / từ import trước đó

	c := nodeHTTPClient(5 * time.Second)
	tr, ok := c.Transport.(*http.Transport)
	if !ok || tr.Proxy == nil {
		t.Fatalf("nodeHTTPClient's Transport = %#v; want *http.Transport with Proxy set (nodeHTTPClient must not fall back to the zero-value default, which ignores proxy.conf)", c.Transport)
	}

	req, err := http.NewRequest("GET", "https://vpn2.hangocthanh.io.vn/app", nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := tr.Proxy(req)
	if err != nil {
		t.Fatalf("Proxy(req) error: %v", err)
	}
	if got == nil || got.String() != proxyURL {
		t.Errorf("Proxy(req) = %v, want %s (from proxy.conf, not the environment)", got, proxyURL)
	}
}
