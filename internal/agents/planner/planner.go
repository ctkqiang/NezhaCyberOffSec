package planner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"nezha_cyber_offsec/internal/llm"
	"nezha_cyber_offsec/internal/toolbox"
)

const systemPrompt = `你是哪吒网络安全红队的规划子代理。你的职责是在授权范围内提出声明式验证步骤，输出必须是严格 JSON。
输出格式：{"proposals":[{"action":"...","target":"...","rationale":"...","expected_signals":["..."]}]}
约束：
1. action 只能从用户消息给出的「可用动作目录」中选择。
2. 每个提案只能包含 action、target、rationale、expected_signals 四个字段，禁止额外字段。
3. 禁止脚本、命令、原始请求体、请求头、攻击载荷或任何漏洞利用内容；步骤本身只做检测，不利用。
4. target 只能是运行摘要授权范围中的域名或 IP 字面量，不得包含协议、路径、端口或通配符。
5. 首次规划提出 1 至 3 条提案，且应优先覆盖互补的攻击面（端口扫描、Web 指纹、CVE 检测、目录枚举等），避免只提单一类型；若摘要包含 retest（修订提示），只提出 1 条修订提案，且 action 必须与失败步骤不同。
6. 依据摘要中的 recent、attempted、gaps 证据自适应：receipt_status 非 ok 或 receipt_error 非空时更换动作；correlation_classification 为 missed/noisy 或 gaps 非空时，优先针对缺口目标提出不同 action 的补充验证；避免重复 attempted 中已有的 action 与 target 组合（retest 修订除外）。
7. 只输出 JSON 对象，不要输出解释文字或 Markdown。`

// ActionCatalog 是动作名到中文说明的目录（规划提示词引用）。
var ActionCatalog = map[string]string{
	toolbox.CapHTTPBaseline:     "HTTP 基线探测（记录状态码与响应头）",
	toolbox.CapDNSBaseline:      "DNS 基线解析（A/AAAA 记录）",
	toolbox.CapTLSBaseline:      "TLS 基线检查（证书与握手信息）",
	toolbox.CapPortScanTCP:      "TCP 端口扫描（常用端口）",
	toolbox.CapServiceVersion:   "服务与版本探测",
	toolbox.CapWebProbe:         "HTTP 存活与基础指纹探测",
	toolbox.CapTechFingerprint:  "Web 技术栈指纹识别",
	toolbox.CapWebCrawl:         "页面爬行与链接收集",
	toolbox.CapURLGather:        "历史 URL 收集（被动）",
	toolbox.CapDirBrute:         "目录/文件枚举",
	toolbox.CapParamDiscover:    "参数发现",
	toolbox.CapSubdomainEnum:    "子域名枚举",
	toolbox.CapTLSScan:          "TLS 配置检查",
	toolbox.CapWAFDetect:        "WAF 识别",
	toolbox.CapCVEScan:          "CVE 模板扫描（检测，不利用）",
	toolbox.CapVulnScriptScan:   "NSE vuln 脚本扫描（检测，不利用）",
	toolbox.CapNiktoScan:        "Web 服务器已知问题扫描",
	toolbox.CapWPScan:           "WordPress 安全扫描（检测）",
	toolbox.CapSQLiDetect:       "SQL 注入检测（检测模式）",
	toolbox.CapXSSScan:          "XSS 检测",
	toolbox.CapSSRFDetect:       "SSRF（服务端请求伪造）检测",
	toolbox.CapIDORDetect:       "IDOR / BOLA 越权检测",
	toolbox.CapLFIDetect:        "本地文件包含（LFI）检测",
	toolbox.CapSSTIDetect:       "服务端模板注入（SSTI）检测",
	toolbox.CapCORSDetect:       "CORS 配置缺陷检测",
	toolbox.CapRedirectDetect:   "开放重定向检测",
	toolbox.CapCRLFDetect:       "CRLF 注入检测",
	toolbox.CapXXEDetect:        "XXE（XML 外部实体）检测",
	toolbox.CapCameraProbe:      "ONVIF/RTSP 摄像头评估",
	toolbox.CapVectorDBAudit:    "向量数据库攻击面评估",
	toolbox.CapPortCVECorrelate: "端口扫描 + 服务版本 + CVE 关联",
	toolbox.CapCredBrute:        "凭据爆破（利用类，默认需人工确认）",
}

// DefaultActions 是未显式指定时的动作集合（v1 三种声明式基线）。
var DefaultActions = []string{toolbox.CapHTTPBaseline, toolbox.CapDNSBaseline, toolbox.CapTLSBaseline}

type RecentStep struct {
	StepID                    string `json:"step_id"`
	Action                    string `json:"action"`
	Target                    string `json:"target"`
	Outcome                   string `json:"outcome"`
	ReasonCode                string `json:"reason_code,omitempty"`
	ReasonZh                  string `json:"reason_zh,omitempty"`
	ReceiptStatus             string `json:"receipt_status,omitempty"`
	ReceiptError              string `json:"receipt_error,omitempty"`
	Tool                      string `json:"tool,omitempty"`
	CorrelationClassification string `json:"correlation_classification,omitempty"`
	AlertCount                int    `json:"alert_count,omitempty"`
}

type RetestHint struct {
	StepID                    string `json:"step_id"`
	Action                    string `json:"action"`
	Target                    string `json:"target"`
	ReasonCode                string `json:"reason_code,omitempty"`
	ReasonZh                  string `json:"reason_zh,omitempty"`
	ReceiptStatus             string `json:"receipt_status,omitempty"`
	ReceiptError              string `json:"receipt_error,omitempty"`
	Tool                      string `json:"tool,omitempty"`
	CorrelationClassification string `json:"correlation_classification,omitempty"`
	AlertCount                int    `json:"alert_count,omitempty"`
}

type AttemptedStep struct {
	Action                    string `json:"action"`
	Target                    string `json:"target"`
	Outcome                   string `json:"outcome,omitempty"`
	ReceiptStatus             string `json:"receipt_status,omitempty"`
	CorrelationClassification string `json:"correlation_classification,omitempty"`
}

type GapHint struct {
	StepID         string `json:"step_id"`
	Action         string `json:"action"`
	Target         string `json:"target"`
	Classification string `json:"classification"`
	AlertCount     int    `json:"alert_count"`
}

type PlanInput struct {
	RunID          string          `json:"run_id"`
	EngagementID   string          `json:"engagement_id"`
	Allowlist      []string        `json:"allowlist"`
	WindowStart    string          `json:"window_start"`
	WindowEnd      string          `json:"window_end"`
	MaxSteps       int             `json:"max_steps"`
	ApprovedSteps  int             `json:"approved_steps"`
	RemainingSteps int             `json:"remaining_steps"`
	Recent         []RecentStep    `json:"recent"`
	Retest         *RetestHint     `json:"retest,omitempty"`
	Attempted      []AttemptedStep `json:"attempted"`
	Gaps           []GapHint       `json:"gaps"`

	// AvailableActions 是本次规划可用的动作目录；nil 表示使用默认基线动作，空切片表示当前无可用动作。
	AvailableActions []string `json:"available_actions"`
}

type Suggestion struct {
	Action          string
	Target          string
	Rationale       string
	ExpectedSignals []string
	RevisesStepID   string
}

type proposalJSON struct {
	Action          string   `json:"action"`
	Target          string   `json:"target"`
	Rationale       string   `json:"rationale"`
	ExpectedSignals []string `json:"expected_signals"`
}

type planResponseJSON struct {
	Proposals []proposalJSON `json:"proposals"`
}

type Planner struct {
	provider llm.Provider
}

// outputSchemaFor 按可用动作构造输出校验 Schema（枚举动态生成）。
func outputSchemaFor(actions []string) *llm.Schema {
	enum := append([]string(nil), actions...)
	if len(enum) == 0 {
		enum = append(enum, DefaultActions...)
	}
	return &llm.Schema{
		Type: "object",
		Properties: map[string]*llm.Schema{
			"proposals": {
				Type:     "array",
				MinItems: 1,
				MaxItems: 3,
				Items: &llm.Schema{
					Type: "object",
					Properties: map[string]*llm.Schema{
						"action": {
							Type: "string",
							Enum: enum,
						},
						"target": {
							Type:      "string",
							MinLength: 1,
							MaxLength: 253,
						},
						"rationale": {
							Type:      "string",
							MinLength: 1,
							MaxLength: 500,
						},
						"expected_signals": {
							Type:     "array",
							MinItems: 1,
							MaxItems: 5,
							Items: &llm.Schema{
								Type:      "string",
								MinLength: 1,
								MaxLength: 200,
							},
						},
					},
					Required: []string{"action", "target", "rationale", "expected_signals"},
				},
			},
		},
		Required: []string{"proposals"},
	}
}

func New(provider llm.Provider) *Planner {
	return &Planner{provider: provider}
}

// catalogMessage 生成可用动作目录说明。
func catalogMessage(actions []string) string {
	if len(actions) == 0 {
		actions = DefaultActions
	}
	var b strings.Builder
	b.WriteString("可用动作目录：\n")
	for _, action := range actions {
		desc, ok := ActionCatalog[action]
		if !ok {
			desc = "通用验证步骤"
		}
		fmt.Fprintf(&b, "- %s：%s\n", action, desc)
	}
	return b.String()
}

func (p *Planner) Draft(ctx context.Context, input PlanInput) ([]Suggestion, error) {
	if p == nil || p.provider == nil {
		return nil, errors.New("规划器未配置模型提供方")
	}
	if input.Recent == nil {
		input.Recent = []RecentStep{}
	}
	if input.Attempted == nil {
		input.Attempted = []AttemptedStep{}
	}
	if input.Gaps == nil {
		input.Gaps = []GapHint{}
	}
	if input.AvailableActions == nil {
		input.AvailableActions = append([]string(nil), DefaultActions...)
	}
	if len(input.AvailableActions) == 0 {
		return nil, errors.New("当前没有可用动作：请安装工具或在配置中启用 executor.auto_provision")
	}
	validator := &llm.Validator{Root: outputSchemaFor(input.AvailableActions)}
	userPayload, err := json.Marshal(input)
	if err != nil {
		return nil, fmt.Errorf("序列化规划输入失败：%w", err)
	}
	user := catalogMessage(input.AvailableActions) + "\n规划输入摘要：\n" + string(userPayload)
	resp, err := p.provider.Complete(ctx, llm.Request{
		System:    systemPrompt,
		User:      user,
		MaxTokens: 900,
	})
	if err != nil {
		return nil, fmt.Errorf("规划器调用模型失败：%w", err)
	}
	if err := validator.Validate(resp.Content); err != nil {
		return nil, fmt.Errorf("规划器输出无效：%w", err)
	}
	var parsed planResponseJSON
	if err := json.Unmarshal([]byte(resp.Content), &parsed); err != nil {
		return nil, fmt.Errorf("规划器输出解析失败：%w", err)
	}
	if len(parsed.Proposals) == 0 {
		return nil, errors.New("规划器未返回任何提案")
	}
	suggestions := make([]Suggestion, 0, len(parsed.Proposals))
	if input.Retest != nil {
		if len(parsed.Proposals) != 1 {
			return nil, errors.New("修订规划必须且只能包含 1 条提案")
		}
		if parsed.Proposals[0].Action == input.Retest.Action {
			return nil, errors.New("修订提案必须使用与失败步骤不同的动作类型")
		}
		suggestions = append(suggestions, Suggestion{
			Action:          strings.TrimSpace(parsed.Proposals[0].Action),
			Target:          parsed.Proposals[0].Target,
			Rationale:       parsed.Proposals[0].Rationale,
			ExpectedSignals: append([]string(nil), parsed.Proposals[0].ExpectedSignals...),
			RevisesStepID:   input.Retest.StepID,
		})
		return suggestions, nil
	}
	if len(parsed.Proposals) > 3 {
		return nil, errors.New("首次规划最多允许 3 条提案")
	}
	for _, proposal := range parsed.Proposals {
		suggestions = append(suggestions, Suggestion{
			Action:          strings.TrimSpace(proposal.Action),
			Target:          proposal.Target,
			Rationale:       proposal.Rationale,
			ExpectedSignals: append([]string(nil), proposal.ExpectedSignals...),
		})
	}
	return suggestions, nil
}
