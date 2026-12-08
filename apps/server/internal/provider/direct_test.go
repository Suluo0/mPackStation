package provider

import (
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/tls"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestIsDirectDownloadURL(t *testing.T) {
	cases := []struct {
		url  string
		want bool
	}{
		// 清单里实际出现的形态：CurseForge CDN 直链。
		{"https://mediafilez.forgecdn.net/files/7790/469/blockui-1.0.211-1.21.1-snapshot.jar", true},
		{"https://edge.forgecdn.net/files/5665/477/alternate_current-mc1.21-1.9.0.jar", true},
		// 平台 CDN 也是直链，只是另有更精确的解析路径。
		{"https://cdn.modrinth.com/data/4K7Q3nqd/versions/iNeJmgFj/x.jar", true},
		{"http://example.com/x.jar", true},
		// 不是「可取的地址」。
		{"ftp://example.com/x.jar", false},
		{"mods/x.jar", false},
		{"", false},
		{"   ", false},
	}
	for _, tc := range cases {
		if got := IsDirectDownloadURL(tc.url); got != tc.want {
			t.Errorf("IsDirectDownloadURL(%q) = %v, want %v", tc.url, got, tc.want)
		}
	}
}

func TestDirectDownloadComputesHashesAndFileName(t *testing.T) {
	body := []byte("fake mod jar content for direct download")
	sum1 := sha1.Sum(body)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %s, want GET", r.Method)
		}
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	// 地址带 %2B（清单里 + 会被转义），落盘文件名必须还原成 '+'。
	var content bytes.Buffer
	receipt, err := DirectDownloadTo(context.Background(), srv.Client(), URLPolicy{AllowPrivateNetworks: true}, srv.URL+"/files/7790/469/blockui-1.0.211%2Bsnapshot.jar", &content)
	if err != nil {
		t.Fatalf("DirectDownload: %v", err)
	}
	if receipt.SHA1 != hex.EncodeToString(sum1[:]) {
		t.Errorf("SHA1 = %s, want %s", receipt.SHA1, hex.EncodeToString(sum1[:]))
	}
	if receipt.Size != int64(len(body)) || int64(content.Len()) != receipt.Size {
		t.Errorf("Size = %d, len(Content) = %d, want %d", receipt.Size, content.Len(), len(body))
	}
	if receipt.FileName != "blockui-1.0.211+snapshot.jar" {
		t.Errorf("FileName = %q, want %q", receipt.FileName, "blockui-1.0.211+snapshot.jar")
	}
	if receipt.URL == "" {
		t.Error("DownloadURL should be recorded for the ledger")
	}
}

func TestDirectDownloadRejectsHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "gone", http.StatusNotFound)
	}))
	defer srv.Close()
	if _, err := DirectDownloadTo(context.Background(), srv.Client(), URLPolicy{AllowPrivateNetworks: true}, srv.URL+"/x.jar", io.Discard); err == nil {
		t.Fatal("expected error on HTTP 404")
	}
}

func TestDirectDownloadToPropagatesStagingFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("payload")) }))
	defer server.Close()
	writer := failingWriter{}
	if _, err := DirectDownloadTo(context.Background(), server.Client(), URLPolicy{AllowPrivateNetworks: true}, server.URL+"/file.jar", writer); err == nil {
		t.Fatal("expected staging write error")
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestDirectDownloadRejectsNonURL(t *testing.T) {
	if _, err := DirectDownload(context.Background(), nil, "mods/x.jar"); err == nil {
		t.Fatal("expected error for a non-URL input")
	}
}

// 回归测试：fileTransferTransport 必须能完成一次真实的 TLS 往返。
//
// 背景（真实踩坑）：曾经为了「让并发下载各自建连」把它配成
// `ForceAttemptHTTP2 = false` + `TLSNextProto = map[...]{}`。这个组合**并不会**
// 把 h2 从 ALPN 里摘掉——服务端照样协商 h2，而 h2 的 handler 已经被空 map 拿掉，
// 于是连接谈成 h2 却没人处理，请求刚写出去就断，所有下载稳定报 `EOF`
// （`Get "https://cdn.modrinth.com/...": EOF`），且与走不走代理无关。
//
// 服务端开着 h2（httptest.EnableHTTP2）时，上面那套配置会让本测试直接失败。
func TestFileTransferTransportCompletesTLSRoundTrip(t *testing.T) {
	body := []byte("jar-bytes")
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body)
	}))
	// 让服务端同时提供 h2 与 http/1.1，复现 CDN 的真实 ALPN 行为。
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()

	tr := fileTransferTransport.Clone()
	tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // 测试自签证书
	c := &http.Client{Timeout: 30 * time.Second, Transport: tr}

	resp, err := c.Get(srv.URL + "/x.jar")
	if err != nil {
		t.Fatalf("file transfer transport failed a TLS round trip: %v", err)
	}
	defer resp.Body.Close()
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if resp.StatusCode != http.StatusOK || !bytes.Equal(got, body) {
		t.Fatalf("status=%d body=%q, want 200 %q", resp.StatusCode, got, body)
	}
	// 协商成什么协议都行，但必须是客户端真能处理的那一个。
	if resp.ProtoMajor != 1 && resp.ProtoMajor != 2 {
		t.Fatalf("unexpected protocol %q", resp.Proto)
	}
	t.Logf("negotiated %s", resp.Proto)
}

// 结构化守卫：绝不能出现「ALPN 可能谈成 h2、却没有 h2 handler」的组合。
//
// 注意上面的往返测试在本机 httptest 下**抓不到**这个 bug —— 本地 TLS 服务端会老实地
// 按客户端给的 ALPN 列表选择，客户端只给 http/1.1 就谈成 http/1.1，一切正常。
// 但实测环境里（真实 CDN + 本机链路）客户端明明只报了 http/1.1，握手结果仍是 `h2`，
// 于是连接谈成 h2 却没人处理，请求刚写出就 EOF。这种情况只有在网络中间设备不守
// ALPN 规矩时才会出现，测试环境造不出来，所以用一个不变量把它钉死。
func TestFileTransferTransportKeepsHTTP2Handler(t *testing.T) {
	if fileTransferTransport.TLSNextProto != nil && len(fileTransferTransport.TLSNextProto) == 0 {
		t.Error("fileTransferTransport has an empty non-nil TLSNextProto: " +
			"this removes the HTTP/2 handler without forcing ALPN down to http/1.1. " +
			"Use Transport.Protocols (Go 1.24+) if you really need to force HTTP/1.1, " +
			"or leave HTTP/2 alone.")
	}
	if !fileTransferTransport.ForceAttemptHTTP2 && fileTransferTransport.TLSNextProto != nil {
		t.Error("ForceAttemptHTTP2=false together with a non-nil TLSNextProto is the known-broken combination")
	}
}

func TestDownloadClientConfig(t *testing.T) {
	if fileTransferTransport.MaxIdleConnsPerHost < 6 {
		t.Errorf("MaxIdleConnsPerHost = %d; parallel downloads need a bigger idle pool", fileTransferTransport.MaxIdleConnsPerHost)
	}
	c := DownloadClient()
	wrapped, ok := c.Transport.(policyRoundTripper)
	transfer, transferOK := func() (*http.Transport, bool) {
		if !ok {
			return nil, false
		}
		tr, ok := wrapped.next.(*http.Transport)
		return tr, ok
	}()
	if !transferOK || transfer.MaxIdleConnsPerHost != fileTransferTransport.MaxIdleConnsPerHost {
		t.Error("DownloadClient must enforce URLPolicy around fileTransferTransport")
	}
	if c.Timeout < time.Minute {
		t.Errorf("DownloadClient timeout = %v, too short for large mods", c.Timeout)
	}
}
