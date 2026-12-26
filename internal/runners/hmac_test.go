package runners

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

const (
	hmacTestEmptySHA256 = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	hmacTestABCSHA256   = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
)

var hmacTestSecret = []byte("bas-test-secret")

func TestBodySHA256KnownVectors(t *testing.T) {
	cases := []struct {
		name string
		body []byte
		want string
	}{
		{name: "空请求体", body: nil, want: hmacTestEmptySHA256},
		{name: "空切片", body: []byte{}, want: hmacTestEmptySHA256},
		{name: "abc向量", body: []byte("abc"), want: hmacTestABCSHA256},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := BodySHA256(tc.body); got != tc.want {
				t.Fatalf("BodySHA256 期望 %q，实际 %q", tc.want, got)
			}
		})
	}
}

func TestCanonicalStringExactLayout(t *testing.T) {
	got := CanonicalString("run-001", "step-001", "2026-05-01T10:00:00Z", "POST", "/api/v1/check", []byte("abc"))
	want := "run-001\nstep-001\n2026-05-01T10:00:00Z\nPOST\n/api/v1/check\n" + hmacTestABCSHA256
	if got != want {
		t.Fatalf("规范串错误：期望 %q，实际 %q", want, got)
	}
	if strings.Count(got, "\n") != 5 {
		t.Fatalf("规范串应包含五个换行分隔符：%q", got)
	}
	emptyBody := CanonicalString("run-001", "step-001", "2026-05-01T10:00:00Z", "GET", "/", nil)
	if !strings.HasSuffix(emptyBody, "\n"+hmacTestEmptySHA256) {
		t.Fatalf("空请求体规范串应以空体摘要结尾：%q", emptyBody)
	}
	if strings.Contains(emptyBody, "\n\n") {
		t.Fatalf("规范串行与行之间不应出现空行：%q", emptyBody)
	}
}

func TestSignKnownVectors(t *testing.T) {
	cases := []struct {
		name      string
		runID     string
		stepID    string
		timestamp string
		method    string
		path      string
		body      []byte
		want      string
	}{
		{
			name:      "空体GET向量",
			runID:     "run-001",
			stepID:    "step-001",
			timestamp: "2026-05-01T10:00:00Z",
			method:    "GET",
			path:      "/",
			body:      nil,
			want:      "aee9c113952db660e81476429593373b778f0697f81060caea9ff4e094eda1cc",
		},
		{
			name:      "带体POST向量",
			runID:     "run-001",
			stepID:    "step-001",
			timestamp: "2026-05-01T10:00:00Z",
			method:    "POST",
			path:      "/api/v1/check",
			body:      []byte("abc"),
			want:      "af8c9e5691c948dd9ac84b01ad2935ab7e48ea4afed82f62a9260027874fa215",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Sign(hmacTestSecret, tc.runID, tc.stepID, tc.timestamp, tc.method, tc.path, tc.body)
			if got != tc.want {
				t.Fatalf("HMAC 签名期望 %q，实际 %q", tc.want, got)
			}
			if len(got) != 64 {
				t.Fatalf("十六进制签名长度应为 64：%d", len(got))
			}
			again := Sign(append([]byte(nil), hmacTestSecret...), tc.runID, tc.stepID, tc.timestamp, tc.method, tc.path, tc.body)
			if again != got {
				t.Fatalf("签名应确定性一致：%q != %q", again, got)
			}
		})
	}
}

func TestSignSensitiveToEveryField(t *testing.T) {
	base := Sign(hmacTestSecret, "run-1", "step-1", "2026-05-01T10:00:00Z", "GET", "/", []byte("body"))
	cases := []struct {
		name      string
		secret    []byte
		runID     string
		stepID    string
		timestamp string
		method    string
		path      string
		body      []byte
	}{
		{name: "密钥变化", secret: []byte("bas-test-secret-2"), runID: "run-1", stepID: "step-1", timestamp: "2026-05-01T10:00:00Z", method: "GET", path: "/", body: []byte("body")},
		{name: "运行标识变化", secret: hmacTestSecret, runID: "run-2", stepID: "step-1", timestamp: "2026-05-01T10:00:00Z", method: "GET", path: "/", body: []byte("body")},
		{name: "步骤标识变化", secret: hmacTestSecret, runID: "run-1", stepID: "step-2", timestamp: "2026-05-01T10:00:00Z", method: "GET", path: "/", body: []byte("body")},
		{name: "时间戳变化", secret: hmacTestSecret, runID: "run-1", stepID: "step-1", timestamp: "2026-05-01T10:00:01Z", method: "GET", path: "/", body: []byte("body")},
		{name: "方法变化", secret: hmacTestSecret, runID: "run-1", stepID: "step-1", timestamp: "2026-05-01T10:00:00Z", method: "POST", path: "/", body: []byte("body")},
		{name: "路径变化", secret: hmacTestSecret, runID: "run-1", stepID: "step-1", timestamp: "2026-05-01T10:00:00Z", method: "GET", path: "/health", body: []byte("body")},
		{name: "请求体变化", secret: hmacTestSecret, runID: "run-1", stepID: "step-1", timestamp: "2026-05-01T10:00:00Z", method: "GET", path: "/", body: []byte("body2")},
		{name: "字段边界拼接不混淆", secret: hmacTestSecret, runID: "run-1\nstep-1", stepID: "", timestamp: "2026-05-01T10:00:00Z", method: "GET", path: "/", body: []byte("body")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Sign(tc.secret, tc.runID, tc.stepID, tc.timestamp, tc.method, tc.path, tc.body)
			if got == base {
				t.Fatalf("字段变化后签名不应与基线相同：%s", got)
			}
			if len(got) != 64 || strings.ContainsAny(got, "GHIJKLMNOPQRSTUVWXYZ ") {
				t.Fatalf("签名应为小写十六进制：%q", got)
			}
		})
	}
}

func TestBuildHeadersAndVerifyHeadersRoundTrip(t *testing.T) {
	eastEight := time.FixedZone("东八区", 8*3600)
	local := time.Date(2026, 5, 1, 18, 0, 0, 123456789, eastEight)
	headers := BuildHeaders(hmacTestSecret, "run-001", "step-001", local, "GET", "/", nil)
	if got := headers.Get(HeaderRunID); got != "run-001" {
		t.Fatalf("运行标识头错误：%q", got)
	}
	if got := headers.Get(HeaderStepID); got != "step-001" {
		t.Fatalf("步骤标识头错误：%q", got)
	}
	wantTimestamp := "2026-05-01T10:00:00.123456789Z"
	if got := headers.Get(HeaderTimestamp); got != wantTimestamp {
		t.Fatalf("时间戳头应为 UTC RFC3339Nano：期望 %q，实际 %q", wantTimestamp, got)
	}
	wantSignature := Sign(hmacTestSecret, "run-001", "step-001", wantTimestamp, "GET", "/", nil)
	if got := headers.Get(HeaderSignature); got != wantSignature {
		t.Fatalf("签名头错误：期望 %q，实际 %q", wantSignature, got)
	}
	if len(headers) != 4 {
		t.Fatalf("归因头应恰好四个：%v", headers)
	}
	if !VerifyHeaders(hmacTestSecret, headers, "run-001", "step-001", "GET", "/", nil) {
		t.Fatal("合法归因头应验证通过")
	}
	if VerifyHeaders(hmacTestSecret, headers, "run-001", "step-001", "POST", "/", nil) {
		t.Fatal("不同方法不应验证通过")
	}
}

func TestVerifyHeadersTamperMatrix(t *testing.T) {
	fixed := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
	valid := BuildHeaders(hmacTestSecret, "run-001", "step-001", fixed, "GET", "/", []byte("body"))
	cases := []struct {
		name    string
		headers func() http.Header
		secret  []byte
		runID   string
		stepID  string
		method  string
		path    string
		body    []byte
		want    bool
	}{
		{name: "原始头验证通过", headers: func() http.Header { return valid.Clone() }, secret: hmacTestSecret, runID: "run-001", stepID: "step-001", method: "GET", path: "/", body: []byte("body"), want: true},
		{name: "空头集合", headers: func() http.Header { return http.Header{} }, secret: hmacTestSecret, runID: "run-001", stepID: "step-001", method: "GET", path: "/", body: []byte("body")},
		{name: "缺少签名头", headers: func() http.Header {
			h := valid.Clone()
			h.Del(HeaderSignature)
			return h
		}, secret: hmacTestSecret, runID: "run-001", stepID: "step-001", method: "GET", path: "/", body: []byte("body")},
		{name: "空签名头", headers: func() http.Header {
			h := valid.Clone()
			h.Set(HeaderSignature, "")
			return h
		}, secret: hmacTestSecret, runID: "run-001", stepID: "step-001", method: "GET", path: "/", body: []byte("body")},
		{name: "签名被篡改", headers: func() http.Header {
			h := valid.Clone()
			h.Set(HeaderSignature, strings.Repeat("0", 64))
			return h
		}, secret: hmacTestSecret, runID: "run-001", stepID: "step-001", method: "GET", path: "/", body: []byte("body")},
		{name: "签名大小写变化", headers: func() http.Header {
			h := valid.Clone()
			h.Set(HeaderSignature, strings.ToUpper(h.Get(HeaderSignature)))
			return h
		}, secret: hmacTestSecret, runID: "run-001", stepID: "step-001", method: "GET", path: "/", body: []byte("body")},
		{name: "运行标识头被篡改", headers: func() http.Header {
			h := valid.Clone()
			h.Set(HeaderRunID, "run-002")
			return h
		}, secret: hmacTestSecret, runID: "run-001", stepID: "step-001", method: "GET", path: "/", body: []byte("body")},
		{name: "步骤标识头被篡改", headers: func() http.Header {
			h := valid.Clone()
			h.Set(HeaderStepID, "step-002")
			return h
		}, secret: hmacTestSecret, runID: "run-001", stepID: "step-001", method: "GET", path: "/", body: []byte("body")},
		{name: "时间戳头缺失", headers: func() http.Header {
			h := valid.Clone()
			h.Del(HeaderTimestamp)
			return h
		}, secret: hmacTestSecret, runID: "run-001", stepID: "step-001", method: "GET", path: "/", body: []byte("body")},
		{name: "时间戳被篡改", headers: func() http.Header {
			h := valid.Clone()
			h.Set(HeaderTimestamp, "2026-05-01T10:00:01Z")
			return h
		}, secret: hmacTestSecret, runID: "run-001", stepID: "step-001", method: "GET", path: "/", body: []byte("body")},
		{name: "密钥不匹配", headers: func() http.Header { return valid.Clone() }, secret: []byte("other-secret"), runID: "run-001", stepID: "step-001", method: "GET", path: "/", body: []byte("body")},
		{name: "空密钥", headers: func() http.Header { return valid.Clone() }, secret: nil, runID: "run-001", stepID: "step-001", method: "GET", path: "/", body: []byte("body")},
		{name: "期望运行标识不一致", headers: func() http.Header { return valid.Clone() }, secret: hmacTestSecret, runID: "run-002", stepID: "step-001", method: "GET", path: "/", body: []byte("body")},
		{name: "期望步骤标识不一致", headers: func() http.Header { return valid.Clone() }, secret: hmacTestSecret, runID: "run-001", stepID: "step-002", method: "GET", path: "/", body: []byte("body")},
		{name: "方法被篡改", headers: func() http.Header { return valid.Clone() }, secret: hmacTestSecret, runID: "run-001", stepID: "step-001", method: "POST", path: "/", body: []byte("body")},
		{name: "路径被篡改", headers: func() http.Header { return valid.Clone() }, secret: hmacTestSecret, runID: "run-001", stepID: "step-001", method: "GET", path: "/admin", body: []byte("body")},
		{name: "请求体被篡改", headers: func() http.Header { return valid.Clone() }, secret: hmacTestSecret, runID: "run-001", stepID: "step-001", method: "GET", path: "/", body: []byte("body2")},
		{name: "请求体置空", headers: func() http.Header { return valid.Clone() }, secret: hmacTestSecret, runID: "run-001", stepID: "step-001", method: "GET", path: "/", body: nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := VerifyHeaders(tc.secret, tc.headers(), tc.runID, tc.stepID, tc.method, tc.path, tc.body); got != tc.want {
				t.Fatalf("VerifyHeaders 期望 %v，实际 %v", tc.want, got)
			}
		})
	}
}

func TestDeriveRequestTable(t *testing.T) {
	cases := []struct {
		name       string
		action     string
		target     string
		wantMethod string
		wantPath   string
		wantBody   []byte
		wantOK     bool
	}{
		{name: "HTTP基线", action: "http_baseline", target: "example.com", wantMethod: http.MethodGet, wantPath: "/", wantOK: true},
		{name: "DNS基线", action: "dns_baseline", target: "api.example.com", wantMethod: "DNS", wantPath: "api.example.com", wantOK: true},
		{name: "TLS基线", action: "tls_baseline", target: "tls.example.com", wantMethod: "TLS", wantPath: "tls.example.com", wantOK: true},
		{name: "未知动作", action: "shell", target: "example.com"},
		{name: "空动作", action: "", target: "example.com"},
		{name: "大小写敏感", action: "HTTP_BASELINE", target: "example.com"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			method, path, body, ok := DeriveRequest(tc.action, tc.target)
			if ok != tc.wantOK {
				t.Fatalf("ok 期望 %v，实际 %v", tc.wantOK, ok)
			}
			if method != tc.wantMethod || path != tc.wantPath {
				t.Fatalf("请求推导期望 (%q,%q)，实际 (%q,%q)", tc.wantMethod, tc.wantPath, method, path)
			}
			if len(body) != len(tc.wantBody) {
				t.Fatalf("请求体期望 %v，实际 %v", tc.wantBody, body)
			}
		})
	}
}
