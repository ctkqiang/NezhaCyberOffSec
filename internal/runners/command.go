package runners

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"nezha_cyber_offsec/internal/toolbox"
)

// maxBufferBytes 是内存中保留的输出上限；超出的部分仍写入落盘与哈希。
const maxBufferBytes = 64 * 1024

// CommandExecutor 把声明式能力解析为具体工具并真实执行。
// 执行前按需自动安装缺失工具（临时前缀），参数由注册表模板展开，
// 绝不拼接 shell 字符串。
type CommandExecutor struct {
	Registry    *toolbox.Registry
	Provisioner *toolbox.Provisioner
	Inventory   *toolbox.Inventory // 运行级工具清单（安装后同步更新）

	// ProvisionerFor 按运行返回独立安装器（每运行一个临时前缀，互不踩踏）。
	ProvisionerFor func(runID string) *toolbox.Provisioner

	// OnStart 在命令真实启动前回调（供引擎写入 step.executing 事件）。
	OnStart func(info StartInfo)
	// OnOutput 以节流分块回调执行输出（供控制台实时展示；seq 从 0 递增）。
	OnOutput func(runID, stepID string, seq int, chunk []byte)
	// OnProvision 在自动安装开始前回调（供引擎写入 toolbox.provisioning 事件）。
	OnProvision func(runID, tool, method, pkg string)

	Secret      []byte
	Timeout     time.Duration // 单步骤执行超时（默认 10 分钟）
	ArtifactDir string        // 输出落盘根目录
	Wordlist    string        // {wordlist} 占位符使用的词表路径

	AllowProvision bool
	IsRoot         bool
	Now            func() time.Time

	mu sync.Mutex // 序列化盘点变更与自动安装
}

// StartInfo 描述一次即将开始的真实执行。
type StartInfo struct {
	RunID      string
	StepID     string
	Tool       string
	Capability string
	Target     string
	Argv       []string
}

// NewCommandExecutor 构造真实执行器；registry/inventory 为空时使用内置目录与空清单。
func NewCommandExecutor(registry *toolbox.Registry, provisioner *toolbox.Provisioner, inventory *toolbox.Inventory, secret []byte, artifactDir string) *CommandExecutor {
	if registry == nil {
		registry = toolbox.DefaultRegistry()
	}
	if inventory == nil {
		inventory = &toolbox.Inventory{Found: make(map[string]toolbox.FoundTool)}
	}
	if provisioner == nil {
		provisioner = toolbox.NewProvisioner(registry, filepath.Join(artifactDir, ".toolbin"))
	}
	copied := make([]byte, len(secret))
	copy(copied, secret)
	return &CommandExecutor{
		Registry:    registry,
		Provisioner: provisioner,
		Inventory:   inventory,
		Secret:      copied,
		Timeout:     10 * time.Minute,
		ArtifactDir: artifactDir,
		Now:         time.Now,
	}
}

// Execute 解析能力 → 按需安装 → 展开模板 → 直接进程执行 → 落盘与哈希。
func (c *CommandExecutor) Execute(ctx context.Context, step ApprovedStep) (Receipt, error) {
	if ctx != nil && ctx.Err() != nil {
		return Receipt{}, ctx.Err()
	}
	if step.RunID == "" || step.StepID == "" {
		return Receipt{}, errors.New("命令执行器缺少运行或步骤标识")
	}
	if _, ok := c.Registry.Capability(step.Action); !ok {
		return Receipt{}, fmt.Errorf("不支持的步骤能力：%s", step.Action)
	}
	start := c.Now()
	c.mu.Lock()
	choice, err := c.Registry.Resolve(c.Inventory, step.Action, toolbox.Options{AllowProvision: c.AllowProvision, IsRoot: c.IsRoot})
	c.mu.Unlock()
	if err != nil {
		return Receipt{Status: "unavailable", ElapsedMS: elapsedSince(start, c.Now), Simulated: false, Capability: step.Action, ExitCode: -1, ErrorZh: err.Error()}, nil
	}
	provisioned := false
	provisionMethod := ""
	provisioner := c.Provisioner
	if c.ProvisionerFor != nil {
		provisioner = c.ProvisionerFor(step.RunID)
	}
	if choice.Recipe != nil {
		if provisioner == nil {
			return Receipt{Status: "unavailable", ElapsedMS: elapsedSince(start, c.Now), Simulated: false, Capability: step.Action, Tool: choice.Tool, ExitCode: -1, ErrorZh: "需要自动安装工具但未配置安装器"}, nil
		}
		if c.OnProvision != nil {
			c.OnProvision(step.RunID, choice.Tool, choice.Recipe.Method, choice.Recipe.Package)
		}
		found, provisionErr := provisioner.Provision(ctx, choice.Tool)
		if provisionErr != nil {
			return Receipt{Status: "failed", ElapsedMS: elapsedSince(start, c.Now), Simulated: false, Capability: step.Action, Tool: choice.Tool, ExitCode: -1, ErrorZh: provisionErr.Error()}, nil
		}
		c.mu.Lock()
		if c.Inventory.Found == nil {
			c.Inventory.Found = make(map[string]toolbox.FoundTool)
		}
		c.Inventory.Found[choice.Tool] = found
		c.mu.Unlock()
		choice.Path = found.Path
		provisioned = true
		provisionMethod = choice.Recipe.Method
	}
	spec, ok := c.Registry.Tool(choice.Tool)
	if !ok {
		return Receipt{Status: "unavailable", ElapsedMS: elapsedSince(start, c.Now), Simulated: false, Capability: step.Action, Tool: choice.Tool, ExitCode: -1, ErrorZh: "解析出的工具未注册：" + choice.Tool}, nil
	}
	argv, err := c.expandArgs(spec, choice.Tool, step)
	if err != nil {
		return Receipt{Status: "unavailable", ElapsedMS: elapsedSince(start, c.Now), Simulated: false, Capability: step.Action, Tool: choice.Tool, ExitCode: -1, ErrorZh: err.Error()}, nil
	}
	artifactPath := filepath.Join(c.ArtifactDir, step.RunID, step.StepID+".out")
	if err := os.MkdirAll(filepath.Dir(artifactPath), 0o755); err != nil {
		return Receipt{Status: "failed", ElapsedMS: elapsedSince(start, c.Now), Simulated: false, Capability: step.Action, Tool: choice.Tool, ExitCode: -1, ErrorZh: "创建产物目录失败：" + err.Error()}, nil
	}

	runCtx, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, choice.Path, argv...)
	prefix := ""
	if provisioner != nil {
		prefix = provisioner.Prefix
	}
	cmd.Env = execEnv(prefix)
	setProcessGroup(cmd)
	if spec.StdinTarget {
		cmd.Stdin = strings.NewReader(step.Target + "\n")
	}
	outFile, err := os.OpenFile(artifactPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return Receipt{Status: "failed", ElapsedMS: elapsedSince(start, c.Now), Simulated: false, Capability: step.Action, Tool: choice.Tool, ExitCode: -1, ErrorZh: "创建产物文件失败：" + err.Error()}, nil
	}
	defer outFile.Close()
	hasher := sha256.New()
	buffer := &limitedBuffer{limit: maxBufferBytes}
	chunks := newChunkWriter(c, step.RunID, step.StepID)
	cmd.Stdout = io.MultiWriter(hasher, outFile, buffer, chunks)
	cmd.Stderr = io.MultiWriter(hasher, outFile, buffer, chunks)

	if c.OnStart != nil {
		argvCopy := append([]string(nil), argv...)
		c.OnStart(StartInfo{RunID: step.RunID, StepID: step.StepID, Tool: choice.Tool, Capability: step.Action, Target: step.Target, Argv: argvCopy})
	}
	runErr := cmd.Run()
	chunks.Finish()
	exitCode := 0
	if cmd.ProcessState != nil {
		exitCode = cmd.ProcessState.ExitCode()
	}
	elapsed := elapsedSince(start, c.Now)
	hash := hex.EncodeToString(hasher.Sum(nil))

	info, statErr := outFile.Stat()
	outputBytes := int64(0)
	if statErr == nil {
		outputBytes = info.Size()
	}
	status := "ok"
	errZh := ""
	if runErr != nil {
		status = "failed"
		switch {
		case errors.Is(runCtx.Err(), context.DeadlineExceeded):
			errZh = "执行超时：" + c.Timeout.String()
		case ctx != nil && ctx.Err() != nil:
			errZh = "执行被取消"
		default:
			errZh = fmt.Sprintf("工具退出码 %d：%s", exitCode, buffer.String())
		}
	}
	return Receipt{
		Status:          status,
		ElapsedMS:       elapsed,
		Simulated:       false,
		Tool:            choice.Tool,
		Capability:      step.Action,
		ExitCode:        exitCode,
		ArtifactPath:    artifactPath,
		OutputHash:      hash,
		OutputBytes:     outputBytes,
		Provisioned:     provisioned,
		ProvisionMethod: provisionMethod,
		ErrorZh:         errZh,
	}, nil
}

// expandArgs 按工具模板展开占位符。
func (c *CommandExecutor) expandArgs(spec *toolbox.ToolSpec, tool string, step ApprovedStep) ([]string, error) {
	tmpl, ok := spec.ArgTemplates[step.Action]
	if !ok {
		return nil, fmt.Errorf("工具 %s 未注册能力 %s 的参数模板", tool, step.Action)
	}
	method, path := step.Method, step.Path
	if method == "" || path == "" {
		method, path = "EXEC", "/"+step.Action
	}
	var headers map[string]string
	argv := make([]string, 0, len(tmpl))
	for _, part := range tmpl {
		expanded, needsHeader := expandPlaceholder(part, step)
		if needsHeader && headers == nil {
			built := BuildHeaders(c.Secret, step.RunID, step.StepID, c.Now().UTC(), method, path, step.Body)
			headers = map[string]string{
				HeaderRunID:     built.Get(HeaderRunID),
				HeaderSignature: built.Get(HeaderSignature),
				HeaderStepID:    built.Get(HeaderStepID),
				HeaderTimestamp: built.Get(HeaderTimestamp),
			}
		}
		switch {
		case strings.Contains(expanded, "{wordlist}"):
			if c.Wordlist == "" {
				return nil, errors.New("参数模板需要词表但未配置 wordlist")
			}
			expanded = strings.ReplaceAll(expanded, "{wordlist}", c.Wordlist)
		case strings.Contains(expanded, "{artifact}"):
			artifact := filepath.Join(c.ArtifactDir, step.RunID, step.StepID+".tool.out")
			expanded = strings.ReplaceAll(expanded, "{artifact}", artifact)
		case needsHeader:
			expanded = strings.ReplaceAll(expanded, "{h_run}", headers[HeaderRunID])
			expanded = strings.ReplaceAll(expanded, "{h_sig}", headers[HeaderSignature])
			expanded = strings.ReplaceAll(expanded, "{h_step}", headers[HeaderStepID])
			expanded = strings.ReplaceAll(expanded, "{h_ts}", headers[HeaderTimestamp])
		}
		argv = append(argv, expanded)
	}
	return argv, nil
}

// expandPlaceholder 展开 {target} 并报告该参数是否携带归因头占位符。
func expandPlaceholder(part string, step ApprovedStep) (string, bool) {
	needsHeader := strings.Contains(part, "{h_run}") || strings.Contains(part, "{h_sig}") || strings.Contains(part, "{h_step}") || strings.Contains(part, "{h_ts}")
	return strings.ReplaceAll(part, "{target}", step.Target), needsHeader
}

// execEnv 构造执行环境：临时前缀目录与 venv/bin 优先于系统 PATH。
func execEnv(prefix string) []string {
	extra := []string{prefix, filepath.Join(prefix, "venv", "bin"), filepath.Join(prefix, "venv", "Scripts")}
	path := strings.Join(extra, ":")
	if systemPath := os.Getenv("PATH"); systemPath != "" {
		path += ":" + systemPath
	}
	env := append([]string(nil), os.Environ()...)
	replaced := false
	for i, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			env[i] = "PATH=" + path
			replaced = true
			break
		}
	}
	if !replaced {
		env = append(env, "PATH="+path)
	}
	return env
}

// limitedBuffer 只保留前 limit 字节的输出。
type limitedBuffer struct {
	buf   strings.Builder
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.buf.Len() < b.limit {
		remaining := b.limit - b.buf.Len()
		if len(p) > remaining {
			p = p[:remaining]
		}
		b.buf.Write(p)
	}
	return len(p), nil
}

func (b *limitedBuffer) String() string {
	return strings.TrimSpace(b.buf.String())
}

// chunkFlushBytes 是输出分块的触发阈值；达到该字节数即回调一次。
const chunkFlushBytes = 512

// maxChunksPerStep 是单步骤输出分块的回调上限。
const maxChunksPerStep = 200

// chunkWriter 把执行输出按字节阈值节流分块后回调给 OnOutput。
type chunkWriter struct {
	executor  *CommandExecutor
	runID     string
	stepID    string
	buf       []byte
	seq       int
	chunks    int
	discarded bool
}

func newChunkWriter(executor *CommandExecutor, runID, stepID string) *chunkWriter {
	return &chunkWriter{executor: executor, runID: runID, stepID: stepID}
}

func (w *chunkWriter) Write(p []byte) (int, error) {
	w.buf = append(w.buf, p...)
	if len(w.buf) >= chunkFlushBytes {
		w.flush()
	}
	return len(p), nil
}

func (w *chunkWriter) flush() {
	if len(w.buf) == 0 {
		return
	}
	if !w.discarded {
		if w.chunks >= maxChunksPerStep {
			w.discarded = true
		} else if w.executor.OnOutput != nil {
			chunk := append([]byte(nil), w.buf...)
			w.executor.OnOutput(w.runID, w.stepID, w.seq, chunk)
			w.seq++
		}
		w.chunks++
	}
	w.buf = w.buf[:0]
}

// Finish 冲刷剩余缓冲（命令结束时调用）。
func (w *chunkWriter) Finish() {
	w.flush()
}

func elapsedSince(start time.Time, now func() time.Time) int64 {
	return now().Sub(start).Milliseconds()
}
