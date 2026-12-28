package runners

import "context"

type ApprovedStep struct {
	RunID  string
	StepID string
	Action string
	Target string
	Method string
	Path   string
	Body   []byte
}

type Receipt struct {
	Status    string `json:"status"`
	ElapsedMS int64  `json:"elapsed_ms"`
	Simulated bool   `json:"simulated"`
	// 以下字段仅真实执行器写入（Simulated=false）。
	Tool            string `json:"tool,omitempty"`             // 实际执行的工具规范名
	Capability      string `json:"capability,omitempty"`       // 步骤能力
	ExitCode        int    `json:"exit_code"`                  // 工具退出码（未启动为 -1）
	ArtifactPath    string `json:"artifact_path,omitempty"`    // 输出落盘路径
	OutputHash      string `json:"output_hash,omitempty"`      // 输出 SHA-256（十六进制）
	OutputBytes     int64  `json:"output_bytes,omitempty"`     // 输出字节数
	Provisioned     bool   `json:"provisioned,omitempty"`      // 本次执行前是否自动安装了工具
	ProvisionMethod string `json:"provision_method,omitempty"` // 自动安装方法（go/pip/brew/github_release）
	ErrorZh         string `json:"error_zh,omitempty"`         // 失败原因（中文）
}

type Executor interface {
	Execute(ctx context.Context, step ApprovedStep) (Receipt, error)
}
