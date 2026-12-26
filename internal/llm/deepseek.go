package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

type DeepSeekConfig struct {
	APIKey           string
	Model            string
	BaseURL          string
	Timeout          time.Duration
	MaxResponseBytes int64
}

type DeepSeekClient struct {
	apiKey           string
	model            string
	endpoint         string
	client           *http.Client
	maxResponseBytes int64
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type responseFormat struct {
	Type string `json:"type"`
}

type chatCompletionRequest struct {
	Model          string         `json:"model"`
	Messages       []chatMessage  `json:"messages"`
	ResponseFormat responseFormat `json:"response_format"`
	Temperature    float64        `json:"temperature"`
	MaxTokens      int            `json:"max_tokens,omitempty"`
	Stream         bool           `json:"stream"`
}

type chatCompletionResponse struct {
	Model   string `json:"model"`
	Choices []struct {
		Message struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
}

func NewDeepSeekClient(cfg DeepSeekConfig) (*DeepSeekClient, error) {
	apiKey := strings.TrimSpace(cfg.APIKey)
	if apiKey == "" {
		return nil, errors.New("缺少 DeepSeek API 密钥配置")
	}
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		return nil, errors.New("缺少 DeepSeek 模型配置")
	}
	baseURL := strings.TrimSpace(cfg.BaseURL)
	if baseURL == "" {
		baseURL = "https://api.deepseek.com"
	}
	baseURL = strings.TrimRight(baseURL, "/")
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	maxBytes := cfg.MaxResponseBytes
	if maxBytes <= 0 {
		maxBytes = 1 << 20
	}
	return &DeepSeekClient{
		apiKey:           apiKey,
		model:            model,
		endpoint:         baseURL + "/chat/completions",
		client:           &http.Client{Timeout: timeout},
		maxResponseBytes: maxBytes,
	}, nil
}

func (c *DeepSeekClient) Complete(ctx context.Context, req Request) (Response, error) {
	if strings.TrimSpace(req.System) == "" && strings.TrimSpace(req.User) == "" {
		return Response{}, errors.New("调用 DeepSeek 的请求内容为空")
	}
	messages := make([]chatMessage, 0, 2)
	if req.System != "" {
		messages = append(messages, chatMessage{Role: "system", Content: req.System})
	}
	if req.User != "" {
		messages = append(messages, chatMessage{Role: "user", Content: req.User})
	}
	payload, err := json.Marshal(chatCompletionRequest{
		Model:          c.model,
		Messages:       messages,
		ResponseFormat: responseFormat{Type: "json_object"},
		Temperature:    0,
		MaxTokens:      req.MaxTokens,
		Stream:         false,
	})
	if err != nil {
		return Response{}, fmt.Errorf("构造 DeepSeek 请求失败：%w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(payload))
	if err != nil {
		return Response{}, fmt.Errorf("构造 DeepSeek HTTP 请求失败：%w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)
	resp, err := c.client.Do(httpReq)
	if err != nil {
		return Response{}, fmt.Errorf("调用 DeepSeek 接口失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Response{}, fmt.Errorf("DeepSeek 接口返回异常状态码：%d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, c.maxResponseBytes+1))
	if err != nil {
		return Response{}, fmt.Errorf("读取 DeepSeek 响应失败：%w", err)
	}
	if int64(len(raw)) > c.maxResponseBytes {
		return Response{}, errors.New("DeepSeek 响应超出大小上限")
	}
	var parsed chatCompletionResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return Response{}, errors.New("解析 DeepSeek 响应失败")
	}
	if len(parsed.Choices) == 0 {
		return Response{}, errors.New("DeepSeek 响应缺少候选结果")
	}
	content := strings.TrimSpace(parsed.Choices[0].Message.Content)
	if content == "" {
		return Response{}, errors.New("DeepSeek 返回内容为空")
	}
	model := parsed.Model
	if model == "" {
		model = c.model
	}
	return Response{Content: content, Model: model}, nil
}

func ConfigFromEnv(lookup func(string) string) (DeepSeekConfig, error) {
	if lookup == nil {
		lookup = os.Getenv
	}
	apiKey := strings.TrimSpace(lookup("DEEPSEEK_API_KEY"))
	if apiKey == "" {
		return DeepSeekConfig{}, errors.New("缺少必需环境变量 DEEPSEEK_API_KEY")
	}
	model := strings.TrimSpace(lookup("DEEPSEEK_MODEL"))
	if model == "" {
		return DeepSeekConfig{}, errors.New("缺少必需环境变量 DEEPSEEK_MODEL")
	}
	timeout := 30 * time.Second
	rawTimeout := strings.TrimSpace(lookup("DEEPSEEK_TIMEOUT"))
	if rawTimeout != "" {
		parsed, err := time.ParseDuration(rawTimeout)
		if err != nil {
			seconds, convErr := strconv.Atoi(rawTimeout)
			if convErr != nil {
				return DeepSeekConfig{}, errors.New("DEEPSEEK_TIMEOUT 格式无效，请使用如 30s 或 45 的格式")
			}
			parsed = time.Duration(seconds) * time.Second
		}
		if parsed <= 0 {
			return DeepSeekConfig{}, errors.New("DEEPSEEK_TIMEOUT 必须大于 0")
		}
		timeout = parsed
	}
	baseURL := strings.TrimSpace(lookup("DEEPSEEK_BASE_URL"))
	cfg := DeepSeekConfig{APIKey: apiKey, Model: model, Timeout: timeout, BaseURL: baseURL}
	return cfg, nil
}
