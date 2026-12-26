package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const deepSeekTestKey = "sk-test-secret-key-001"

func assertNoSecret(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		return
	}
	if strings.Contains(err.Error(), deepSeekTestKey) {
		t.Fatalf("错误信息泄漏了 API 密钥：%v", err)
	}
}

func TestDeepSeekClientRequestShapeAndResponse(t *testing.T) {
	var captured struct {
		method     string
		path       string
		auth       string
		accept     string
		contentTyp string
		body       map[string]any
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured.method = r.Method
		captured.path = r.URL.Path
		captured.auth = r.Header.Get("Authorization")
		captured.accept = r.Header.Get("Accept")
		captured.contentTyp = r.Header.Get("Content-Type")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &captured.body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"deepseek-chat-返回","choices":[{"message":{"role":"assistant","content":"  {\"proposals\":[]}  "},"finish_reason":"stop"}]}`))
	}))
	defer server.Close()

	client, err := NewDeepSeekClient(DeepSeekConfig{
		APIKey:  "  " + deepSeekTestKey + "  ",
		Model:   "  deepseek-chat  ",
		BaseURL: server.URL + "///",
	})
	if err != nil {
		t.Fatalf("创建客户端失败：%v", err)
	}
	resp, err := client.Complete(context.Background(), Request{
		System:    "系统提示",
		User:      `{"run_id":"run-1"}`,
		MaxTokens: 512,
	})
	if err != nil {
		t.Fatalf("调用完成接口失败：%v", err)
	}
	if resp.Content != `{"proposals":[]}` {
		t.Fatalf("响应内容应去除首尾空白：%q", resp.Content)
	}
	if resp.Model != "deepseek-chat-返回" {
		t.Fatalf("响应模型应优先使用服务端返回值：%q", resp.Model)
	}
	if captured.method != http.MethodPost {
		t.Fatalf("请求方法应为 POST，实际 %q", captured.method)
	}
	if captured.path != "/chat/completions" {
		t.Fatalf("请求路径应为 /chat/completions，实际 %q", captured.path)
	}
	if captured.auth != "Bearer "+deepSeekTestKey {
		t.Fatalf("Authorization 头错误：%q", captured.auth)
	}
	if captured.contentTyp != "application/json" || captured.accept != "application/json" {
		t.Fatalf("内容协商头错误：Content-Type=%q Accept=%q", captured.contentTyp, captured.accept)
	}
	if captured.body["model"] != "deepseek-chat" {
		t.Fatalf("请求模型错误：%v", captured.body["model"])
	}
	if captured.body["temperature"] != float64(0) {
		t.Fatalf("temperature 应为 0：%v", captured.body["temperature"])
	}
	if captured.body["stream"] != false {
		t.Fatalf("stream 应为 false：%v", captured.body["stream"])
	}
	if captured.body["max_tokens"] != float64(512) {
		t.Fatalf("max_tokens 应为 512：%v", captured.body["max_tokens"])
	}
	format, ok := captured.body["response_format"].(map[string]any)
	if !ok || format["type"] != "json_object" {
		t.Fatalf("response_format 应为 json_object：%v", captured.body["response_format"])
	}
	messages, ok := captured.body["messages"].([]any)
	if !ok || len(messages) != 2 {
		t.Fatalf("messages 应包含两条消息：%v", captured.body["messages"])
	}
	first, _ := messages[0].(map[string]any)
	second, _ := messages[1].(map[string]any)
	if first["role"] != "system" || first["content"] != "系统提示" {
		t.Fatalf("系统消息错误：%v", first)
	}
	if second["role"] != "user" || second["content"] != `{"run_id":"run-1"}` {
		t.Fatalf("用户消息错误：%v", second)
	}
}

func TestDeepSeekClientMessageAssemblyAndModelFallback(t *testing.T) {
	cases := []struct {
		name         string
		req          Request
		wantRoles    []string
		wantContents []string
	}{
		{name: "仅系统消息", req: Request{System: "系统"}, wantRoles: []string{"system"}, wantContents: []string{"系统"}},
		{name: "仅用户消息", req: Request{User: "用户"}, wantRoles: []string{"user"}, wantContents: []string{"用户"}},
		{name: "双消息", req: Request{System: "系统", User: "用户"}, wantRoles: []string{"system", "user"}, wantContents: []string{"系统", "用户"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var seen []any
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, _ := io.ReadAll(r.Body)
				var body map[string]any
				_ = json.Unmarshal(raw, &body)
				seen, _ = body["messages"].([]any)
				if _, exists := body["max_tokens"]; exists {
					t.Errorf("未设置 MaxTokens 时不应发送 max_tokens：%v", body["max_tokens"])
				}
				_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"  结果文本  "}}]}`))
			}))
			defer server.Close()
			client, err := NewDeepSeekClient(DeepSeekConfig{APIKey: deepSeekTestKey, Model: "deepseek-reasoner", BaseURL: server.URL})
			if err != nil {
				t.Fatalf("创建客户端失败：%v", err)
			}
			resp, err := client.Complete(context.Background(), tc.req)
			if err != nil {
				t.Fatalf("调用失败：%v", err)
			}
			if resp.Model != "deepseek-reasoner" {
				t.Fatalf("服务端未返回模型时应回退到配置模型：%q", resp.Model)
			}
			if resp.Content != "结果文本" {
				t.Fatalf("响应内容错误：%q", resp.Content)
			}
			if len(seen) != len(tc.wantRoles) {
				t.Fatalf("消息数量期望 %d，实际 %d", len(tc.wantRoles), len(seen))
			}
			for index, rawMessage := range seen {
				message, _ := rawMessage.(map[string]any)
				if message["role"] != tc.wantRoles[index] || message["content"] != tc.wantContents[index] {
					t.Fatalf("第 %d 条消息错误：%v", index, message)
				}
			}
		})
	}
}

func TestDeepSeekClientErrorsTable(t *testing.T) {
	cases := []struct {
		name        string
		status      int
		body        string
		maxBytes    int64
		req         Request
		canceled    bool
		errContains string
		forbidBody  string
	}{
		{name: "未授权状态码", status: 401, body: `{"error":{"message":"invalid key sk-test-secret-key-001"}}`, req: Request{User: "u"}, errContains: "DeepSeek 接口返回异常状态码：401", forbidBody: "invalid key"},
		{name: "服务端错误状态码", status: 500, body: `内部错误详情不应外泄`, req: Request{User: "u"}, errContains: "DeepSeek 接口返回异常状态码：500", forbidBody: "内部错误详情"},
		{name: "限流状态码", status: 429, body: `{}`, req: Request{User: "u"}, errContains: "DeepSeek 接口返回异常状态码：429"},
		{name: "响应非JSON", status: 200, body: `<html>ok</html>`, req: Request{User: "u"}, errContains: "解析 DeepSeek 响应失败"},
		{name: "响应缺少候选", status: 200, body: `{"model":"deepseek-chat","choices":[]}`, req: Request{User: "u"}, errContains: "DeepSeek 响应缺少候选结果"},
		{name: "响应内容为空", status: 200, body: `{"choices":[{"message":{"content":"   "}}]}`, req: Request{User: "u"}, errContains: "DeepSeek 返回内容为空"},
		{name: "响应超出大小上限", status: 200, body: `{"choices":[{"message":{"content":"` + strings.Repeat("a", 200) + `"}}]}`, maxBytes: 64, req: Request{User: "u"}, errContains: "DeepSeek 响应超出大小上限"},
		{name: "请求内容为空", status: 200, body: `{"choices":[{"message":{"content":"x"}}]}`, req: Request{System: "   ", User: "  "}, errContains: "调用 DeepSeek 的请求内容为空"},
		{name: "上下文已取消", status: 200, body: `{"choices":[{"message":{"content":"x"}}]}`, req: Request{User: "u"}, canceled: true, errContains: "调用 DeepSeek 接口失败"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				if tc.canceled {
					<-r.Context().Done()
					return
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			client, err := NewDeepSeekClient(DeepSeekConfig{
				APIKey:           deepSeekTestKey,
				Model:            "deepseek-chat",
				BaseURL:          server.URL,
				Timeout:          2 * time.Second,
				MaxResponseBytes: tc.maxBytes,
			})
			if err != nil {
				t.Fatalf("创建客户端失败：%v", err)
			}
			ctx := context.Background()
			if tc.canceled {
				cancelCtx, cancel := context.WithCancel(ctx)
				cancel()
				ctx = cancelCtx
			}
			resp, err := client.Complete(ctx, tc.req)
			if err == nil {
				t.Fatalf("期望错误包含 %q，实际成功返回 %+v", tc.errContains, resp)
			}
			if !strings.Contains(err.Error(), tc.errContains) {
				t.Fatalf("错误信息应包含 %q，实际 %q", tc.errContains, err.Error())
			}
			if tc.forbidBody != "" && strings.Contains(err.Error(), tc.forbidBody) {
				t.Fatalf("错误信息不应包含响应体内容：%q", err.Error())
			}
			assertNoSecret(t, err)
			if tc.req.System == "   " && tc.req.User == "  " && hits.Load() != 0 {
				t.Fatalf("空请求不应发起 HTTP 调用，实际 %d 次", hits.Load())
			}
			if tc.body == "" && hits.Load() != 0 {
				t.Fatalf("前置校验失败不应发起 HTTP 调用，实际 %d 次", hits.Load())
			}
		})
	}
}

func TestDeepSeekClientTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(500 * time.Millisecond):
		case <-r.Context().Done():
		}
	}))
	defer server.Close()
	client, err := NewDeepSeekClient(DeepSeekConfig{APIKey: deepSeekTestKey, Model: "deepseek-chat", BaseURL: server.URL, Timeout: 30 * time.Millisecond})
	if err != nil {
		t.Fatalf("创建客户端失败：%v", err)
	}
	_, err = client.Complete(context.Background(), Request{User: "u"})
	if err == nil || !strings.Contains(err.Error(), "调用 DeepSeek 接口失败") {
		t.Fatalf("超时应返回调用失败错误：%v", err)
	}
	assertNoSecret(t, err)
}

func TestNewDeepSeekClientValidationAndDefaults(t *testing.T) {
	cases := []struct {
		name        string
		cfg         DeepSeekConfig
		errContains string
	}{
		{name: "空密钥", cfg: DeepSeekConfig{Model: "m"}, errContains: "缺少 DeepSeek API 密钥配置"},
		{name: "空白密钥", cfg: DeepSeekConfig{APIKey: "   ", Model: "m"}, errContains: "缺少 DeepSeek API 密钥配置"},
		{name: "空模型", cfg: DeepSeekConfig{APIKey: deepSeekTestKey}, errContains: "缺少 DeepSeek 模型配置"},
		{name: "空白模型", cfg: DeepSeekConfig{APIKey: deepSeekTestKey, Model: "  "}, errContains: "缺少 DeepSeek 模型配置"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client, err := NewDeepSeekClient(tc.cfg)
			if err == nil || !strings.Contains(err.Error(), tc.errContains) {
				t.Fatalf("期望错误包含 %q，实际 client=%v err=%v", tc.errContains, client, err)
			}
		})
	}
	client, err := NewDeepSeekClient(DeepSeekConfig{APIKey: "  " + deepSeekTestKey + " ", Model: " deepseek-chat "})
	if err != nil {
		t.Fatalf("默认配置应创建成功：%v", err)
	}
	if client.endpoint != "https://api.deepseek.com/chat/completions" {
		t.Fatalf("默认端点错误：%q", client.endpoint)
	}
	if client.apiKey != deepSeekTestKey || client.model != "deepseek-chat" {
		t.Fatalf("密钥或模型未去除空白：%q %q", client.apiKey, client.model)
	}
	if client.client.Timeout != 30*time.Second {
		t.Fatalf("默认超时应为 30 秒：%v", client.client.Timeout)
	}
	if client.maxResponseBytes != 1<<20 {
		t.Fatalf("默认响应上限应为 1MiB：%d", client.maxResponseBytes)
	}
	custom, err := NewDeepSeekClient(DeepSeekConfig{APIKey: "k", Model: "m", BaseURL: " https://gateway.example.test/v1// ", Timeout: 5 * time.Second, MaxResponseBytes: 2048})
	if err != nil {
		t.Fatalf("自定义配置应创建成功：%v", err)
	}
	if custom.endpoint != "https://gateway.example.test/v1/chat/completions" {
		t.Fatalf("自定义端点错误：%q", custom.endpoint)
	}
	if custom.client.Timeout != 5*time.Second || custom.maxResponseBytes != 2048 {
		t.Fatalf("自定义超时或响应上限未生效：%v %d", custom.client.Timeout, custom.maxResponseBytes)
	}
}

func TestDeepSeekErrorNeverLeaksKeyOnGatewayFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+deepSeekTestKey {
			t.Errorf("Authorization 头错误：%q", r.Header.Get("Authorization"))
		}
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("bad gateway for " + deepSeekTestKey))
	}))
	defer server.Close()
	client, err := NewDeepSeekClient(DeepSeekConfig{APIKey: deepSeekTestKey, Model: "deepseek-chat", BaseURL: server.URL})
	if err != nil {
		t.Fatalf("创建客户端失败：%v", err)
	}
	resp, err := client.Complete(context.Background(), Request{User: "u"})
	if err == nil || resp.Content != "" {
		t.Fatalf("应返回错误且不返回内容：%+v %v", resp, err)
	}
	assertNoSecret(t, err)
	if !strings.Contains(err.Error(), "502") {
		t.Fatalf("错误应包含状态码：%v", err)
	}
}

func TestConfigFromEnvTable(t *testing.T) {
	cases := []struct {
		name        string
		env         map[string]string
		wantKey     string
		wantModel   string
		wantTimeout time.Duration
		wantBaseURL string
		errContains string
	}{
		{name: "缺少密钥", env: map[string]string{"DEEPSEEK_MODEL": "deepseek-chat"}, errContains: "缺少必需环境变量 DEEPSEEK_API_KEY"},
		{name: "空白密钥", env: map[string]string{"DEEPSEEK_API_KEY": "  ", "DEEPSEEK_MODEL": "deepseek-chat"}, errContains: "缺少必需环境变量 DEEPSEEK_API_KEY"},
		{name: "缺少模型", env: map[string]string{"DEEPSEEK_API_KEY": "k"}, errContains: "缺少必需环境变量 DEEPSEEK_MODEL"},
		{name: "空白模型", env: map[string]string{"DEEPSEEK_API_KEY": "k", "DEEPSEEK_MODEL": "   "}, errContains: "缺少必需环境变量 DEEPSEEK_MODEL"},
		{name: "必填项并应用默认值", env: map[string]string{"DEEPSEEK_API_KEY": "  key-1 ", "DEEPSEEK_MODEL": " deepseek-chat "}, wantKey: "key-1", wantModel: "deepseek-chat", wantTimeout: 30 * time.Second},
		{name: "超时使用秒单位", env: map[string]string{"DEEPSEEK_API_KEY": "k", "DEEPSEEK_MODEL": "m", "DEEPSEEK_TIMEOUT": "45s"}, wantKey: "k", wantModel: "m", wantTimeout: 45 * time.Second},
		{name: "超时使用纯数字秒", env: map[string]string{"DEEPSEEK_API_KEY": "k", "DEEPSEEK_MODEL": "m", "DEEPSEEK_TIMEOUT": "12"}, wantKey: "k", wantModel: "m", wantTimeout: 12 * time.Second},
		{name: "超时使用分钟", env: map[string]string{"DEEPSEEK_API_KEY": "k", "DEEPSEEK_MODEL": "m", "DEEPSEEK_TIMEOUT": "2m"}, wantKey: "k", wantModel: "m", wantTimeout: 2 * time.Minute},
		{name: "超时使用小数秒", env: map[string]string{"DEEPSEEK_API_KEY": "k", "DEEPSEEK_MODEL": "m", "DEEPSEEK_TIMEOUT": "1.5s"}, wantKey: "k", wantModel: "m", wantTimeout: 1500 * time.Millisecond},
		{name: "超时为零字符串拒绝", env: map[string]string{"DEEPSEEK_API_KEY": "k", "DEEPSEEK_MODEL": "m", "DEEPSEEK_TIMEOUT": "0s"}, errContains: "必须大于 0"},
		{name: "超时为零秒数拒绝", env: map[string]string{"DEEPSEEK_API_KEY": "k", "DEEPSEEK_MODEL": "m", "DEEPSEEK_TIMEOUT": "0"}, errContains: "必须大于 0"},
		{name: "超时为负数拒绝", env: map[string]string{"DEEPSEEK_API_KEY": "k", "DEEPSEEK_MODEL": "m", "DEEPSEEK_TIMEOUT": "-5s"}, errContains: "必须大于 0"},
		{name: "超时格式非法", env: map[string]string{"DEEPSEEK_API_KEY": "k", "DEEPSEEK_MODEL": "m", "DEEPSEEK_TIMEOUT": "soon"}, errContains: "DEEPSEEK_TIMEOUT 格式无效"},
		{name: "兼容网关地址透传并去空白", env: map[string]string{"DEEPSEEK_API_KEY": "k", "DEEPSEEK_MODEL": "m", "DEEPSEEK_BASE_URL": " https://gateway.example.test/v1 "}, wantKey: "k", wantModel: "m", wantTimeout: 30 * time.Second, wantBaseURL: "https://gateway.example.test/v1"},
		{name: "空白超时与地址使用默认值", env: map[string]string{"DEEPSEEK_API_KEY": "k", "DEEPSEEK_MODEL": "m", "DEEPSEEK_TIMEOUT": "  ", "DEEPSEEK_BASE_URL": "  "}, wantKey: "k", wantModel: "m", wantTimeout: 30 * time.Second},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			lookup := func(name string) string { return tc.env[name] }
			cfg, err := ConfigFromEnv(lookup)
			if tc.errContains != "" {
				if err == nil || !strings.Contains(err.Error(), tc.errContains) {
					t.Fatalf("期望错误包含 %q，实际 cfg=%+v err=%v", tc.errContains, cfg, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("期望成功，实际错误：%v", err)
			}
			if cfg.APIKey != tc.wantKey || cfg.Model != tc.wantModel {
				t.Fatalf("密钥或模型错误：%+v", cfg)
			}
			if cfg.Timeout != tc.wantTimeout {
				t.Fatalf("超时期望 %v，实际 %v", tc.wantTimeout, cfg.Timeout)
			}
			if cfg.BaseURL != tc.wantBaseURL {
				t.Fatalf("兼容地址期望 %q，实际 %q", tc.wantBaseURL, cfg.BaseURL)
			}
		})
	}
}

func TestConfigFromEnvUsesProcessEnvironmentWhenLookupNil(t *testing.T) {
	t.Setenv("DEEPSEEK_API_KEY", "env-key")
	t.Setenv("DEEPSEEK_MODEL", "env-model")
	t.Setenv("DEEPSEEK_TIMEOUT", "")
	t.Setenv("DEEPSEEK_BASE_URL", "")
	cfg, err := ConfigFromEnv(nil)
	if err != nil {
		t.Fatalf("读取进程环境失败：%v", err)
	}
	if cfg.APIKey != "env-key" || cfg.Model != "env-model" || cfg.Timeout != 30*time.Second || cfg.BaseURL != "" {
		t.Fatalf("进程环境配置错误：%+v", cfg)
	}
}
