package planner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"nezha_cyber_offsec/internal/llm"
)

const systemPrompt = `你是哪吒网络安全红队的规划子代理。你的职责是在授权范围内提出声明式基线验证步骤，输出必须是严格 JSON。
输出格式：{"proposals":[{"action":"...","target":"...","rationale":"...","expected_signals":["..."]}]}
约束：
1. action 只能是 http_baseline、dns_baseline、tls_baseline。
2. 每个提案只能包含 action、target、rationale、expected_signals 四个字段，禁止额外字段。
3. 禁止脚本、命令、原始请求体、请求头、攻击载荷或任何漏洞利用内容。
4. target 只能是运行摘要授权范围中的域名或 IP 字面量，不得包含协议、路径、端口或通配符。
5. 首次规划提出 1 至 3 条提案；若摘要包含 retest（修订提示），只提出 1 条修订提案，且 action 必须与失败步骤不同。
6. 只输出 JSON 对象，不要输出解释文字或 Markdown。`

type RecentStep struct {
	StepID        string `json:"step_id"`
	Action        string `json:"action"`
	Target        string `json:"target"`
	Outcome       string `json:"outcome"`
	ReasonCode    string `json:"reason_code,omitempty"`
	ReasonZh      string `json:"reason_zh,omitempty"`
	ReceiptStatus string `json:"receipt_status,omitempty"`
}

type RetestHint struct {
	StepID        string `json:"step_id"`
	Action        string `json:"action"`
	Target        string `json:"target"`
	ReasonCode    string `json:"reason_code,omitempty"`
	ReasonZh      string `json:"reason_zh,omitempty"`
	ReceiptStatus string `json:"receipt_status,omitempty"`
}

type PlanInput struct {
	RunID          string       `json:"run_id"`
	EngagementID   string       `json:"engagement_id"`
	Allowlist      []string     `json:"allowlist"`
	WindowStart    string       `json:"window_start"`
	WindowEnd      string       `json:"window_end"`
	MaxSteps       int          `json:"max_steps"`
	ApprovedSteps  int          `json:"approved_steps"`
	RemainingSteps int          `json:"remaining_steps"`
	Recent         []RecentStep `json:"recent"`
	Retest         *RetestHint  `json:"retest,omitempty"`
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
	provider  llm.Provider
	validator *llm.Validator
}

var outputSchema = &llm.Schema{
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
						Enum: []string{"http_baseline", "dns_baseline", "tls_baseline"},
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

func New(provider llm.Provider) *Planner {
	return &Planner{provider: provider, validator: &llm.Validator{Root: outputSchema}}
}

func (p *Planner) Draft(ctx context.Context, input PlanInput) ([]Suggestion, error) {
	if p == nil || p.provider == nil {
		return nil, errors.New("规划器未配置模型提供方")
	}
	if input.Recent == nil {
		input.Recent = []RecentStep{}
	}
	userPayload, err := json.Marshal(input)
	if err != nil {
		return nil, fmt.Errorf("序列化规划输入失败：%w", err)
	}
	resp, err := p.provider.Complete(ctx, llm.Request{
		System:    systemPrompt,
		User:      string(userPayload),
		MaxTokens: 900,
	})
	if err != nil {
		return nil, fmt.Errorf("规划器调用模型失败：%w", err)
	}
	if err := p.validator.Validate(resp.Content); err != nil {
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
			return nil, errors.New("修订提案必须使用与失败步骤不同的基线类型")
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
