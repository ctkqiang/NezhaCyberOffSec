package runners

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"nezha_cyber_offsec/internal/toolbox"
)

const testCapability = "test_echo"

// testRegistry 构造一个封闭的测试注册表：只有 echo 工具，无网络依赖。
func testRegistry() *toolbox.Registry {
	return &toolbox.Registry{
		Tools: map[string]*toolbox.ToolSpec{
			"echo": {
				Name: "echo", Binaries: []string{"echo"}, ProbeArgs: []string{"--version"},
				ArgTemplates: map[string][]string{
					testCapability: {"--target", "{target}", "--note", "固定参数"},
				},
			},
			"echohead": {
				Name: "echohead", Binaries: []string{"echohead"}, ProbeArgs: []string{"--version"},
				ArgTemplates: map[string][]string{
					testCapability: {"-H", "X-Pentest-Run-ID: {h_run}", "-H", "X-Pentest-Signature: {h_sig}", "-H", "X-Pentest-Step-ID: {h_step}", "-H", "X-Pentest-Timestamp: {h_ts}", "--target", "{target}"},
				},
			},
			"echostdin": {
				Name: "echostdin", Binaries: []string{"echostdin"}, ProbeArgs: []string{"--version"}, StdinTarget: true,
				ArgTemplates: map[string][]string{
					testCapability: {},
				},
			},
		},
		Capabilities: map[string]*toolbox.CapabilityDef{
			testCapability: {Name: testCapability, Class: toolbox.ClassBaseline, Candidates: []string{"echohead", "echo", "echostdin"}},
		},
	}
}

// shimExecutable 写入一个回显参数与标准输入的可执行脚本。
func shimExecutable(t *testing.T, dir, name string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	script := "#!/bin/sh\necho \"$@\"\ncat\nexit 0\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("写入 shim 失败：%v", err)
	}
	return path
}

func newTestExecutor(t *testing.T, reg *toolbox.Registry) (*CommandExecutor, *toolbox.Inventory, string) {
	t.Helper()
	dir := t.TempDir()
	shimExecutable(t, dir, "echohead")
	shimExecutable(t, dir, "echo")
	shimExecutable(t, dir, "echostdin")
	inv := &toolbox.Inventory{Found: map[string]toolbox.FoundTool{
		"echo":      {Name: "echo", Path: filepath.Join(dir, "echo")},
		"echohead":  {Name: "echohead", Path: filepath.Join(dir, "echohead")},
		"echostdin": {Name: "echostdin", Path: filepath.Join(dir, "echostdin")},
	}}
	prefix := filepath.Join(t.TempDir(), "toolbin")
	provisioner := toolbox.NewProvisioner(reg, prefix)
	ex := NewCommandExecutor(reg, provisioner, inv, []byte("测试密钥"), filepath.Join(t.TempDir(), "artifacts"))
	ex.Now = func() time.Time { return time.Now() }
	return ex, inv, prefix
}

func approvedStep(action string) ApprovedStep {
	return ApprovedStep{RunID: "run-1", StepID: "step-1", Action: action, Target: "example.com", Method: "EXEC", Path: "/" + action}
}

// TestCommandExecutePriorityAndArgs 验证按优先级选工具并展开模板。
func TestCommandExecutePriorityAndArgs(t *testing.T) {
	reg := testRegistry()
	ex, _, _ := newTestExecutor(t, reg)
	ex.AllowProvision = false
	ex.IsRoot = true
	receipt, err := ex.Execute(t.Context(), approvedStep(testCapability))
	if err != nil {
		t.Fatalf("执行失败：%v", err)
	}
	if receipt.Status != "ok" {
		t.Fatalf("预期 ok，实际 %s：%s", receipt.Status, receipt.ErrorZh)
	}
	if receipt.Simulated {
		t.Fatal("真实执行器回执不应标记为模拟")
	}
	if receipt.Tool != "echohead" {
		t.Fatalf("预期最高优先级 echohead，实际 %s", receipt.Tool)
	}
	if receipt.ArtifactPath == "" || receipt.OutputHash == "" || receipt.OutputBytes <= 0 {
		t.Fatalf("回执缺少产物信息：%+v", receipt)
	}
	// 产物落盘且内容含展开后的参数
	content, err := os.ReadFile(receipt.ArtifactPath)
	if err != nil {
		t.Fatalf("读取产物失败：%v", err)
	}
	text := string(content)
	if !strings.Contains(text, "--target") || !strings.Contains(text, "example.com") {
		t.Fatalf("产物未包含展开后的参数：%s", text)
	}
}

// TestCommandAttributionHeaders 验证归因头被注入且签名可校验。
func TestCommandAttributionHeaders(t *testing.T) {
	reg := testRegistry()
	ex, _, _ := newTestExecutor(t, reg)
	receipt, err := ex.Execute(t.Context(), approvedStep(testCapability))
	if err != nil {
		t.Fatalf("执行失败：%v", err)
	}
	if receipt.Tool != "echohead" {
		t.Fatalf("预期 echohead，实际 %s", receipt.Tool)
	}
	content, err := os.ReadFile(receipt.ArtifactPath)
	if err != nil {
		t.Fatalf("读取产物失败：%v", err)
	}
	text := string(content)
	if !strings.Contains(text, HeaderRunID) || !strings.Contains(text, HeaderSignature) {
		t.Fatalf("产物未包含归因头：%s", text)
	}
	// 从产物中提取签名与时间戳并校验
	re := regexp.MustCompile(`X-Pentest-Signature: ([0-9a-f]{64})`)
	match := re.FindStringSubmatch(string(content))
	if match == nil {
		t.Fatalf("未提取到签名：%s", string(content))
	}
	sig := match[1]
	tsRe := regexp.MustCompile(`X-Pentest-Timestamp: ([^\s]+)`)
	tsMatch := tsRe.FindStringSubmatch(string(content))
	if tsMatch == nil {
		t.Fatal("未提取到时间戳")
	}
	want := Sign([]byte("测试密钥"), "run-1", "step-1", tsMatch[1], "EXEC", "/"+testCapability, nil)
	if sig != want {
		t.Fatalf("签名校验失败：got %s want %s", sig, want)
	}
}

// TestCommandStdinTarget 验证 StdinTarget 工具通过标准输入接收目标。
func TestCommandStdinTarget(t *testing.T) {
	reg := testRegistry()
	// 移除前两个候选，让 echostdin 成为唯一可用工具
	reg.Capabilities[testCapability] = &toolbox.CapabilityDef{Name: testCapability, Class: toolbox.ClassBaseline, Candidates: []string{"echostdin"}}
	ex, _, _ := newTestExecutor(t, reg)
	receipt, err := ex.Execute(t.Context(), approvedStep(testCapability))
	if err != nil {
		t.Fatalf("执行失败：%v", err)
	}
	if receipt.Tool != "echostdin" || receipt.Status != "ok" {
		t.Fatalf("预期 echostdin 执行成功，实际 %+v", receipt)
	}
	content, err := os.ReadFile(receipt.ArtifactPath)
	if err != nil {
		t.Fatalf("读取产物失败：%v", err)
	}
	if !strings.Contains(string(content), "example.com") {
		t.Fatalf("预期目标经标准输入传入，实际：%s", string(content))
	}
}

// TestCommandProvisionOnDemand 验证缺失工具被自动安装后执行。
func TestCommandProvisionOnDemand(t *testing.T) {
	reg := testRegistry()
	ex, inv, _ := newTestExecutor(t, reg)
	ex.AllowProvision = true
	ex.IsRoot = true
	// 清空清单：三个候选全部缺失；echohead 无配方被跳过 → 自动安装 echo（有 go 配方）
	delete(inv.Found, "echohead")
	delete(inv.Found, "echo")
	delete(inv.Found, "echostdin")
	reg.Tools["echo"].Recipes = []toolbox.Recipe{{Method: toolbox.MethodGo, Package: "example.com/fake/echo@latest"}}
	// 注入一个假 go 完成安装：在 GOBIN 下创建 echo 产物
	ex.Provisioner.GoBin = fakeGoForTest(t)

	receipt, err := ex.Execute(t.Context(), approvedStep(testCapability))
	if err != nil {
		t.Fatalf("执行失败：%v", err)
	}
	if receipt.Status != "ok" || !receipt.Provisioned {
		t.Fatalf("预期自动安装后执行成功，实际 %+v", receipt)
	}
	if receipt.Tool != "echo" {
		t.Fatalf("预期安装候选 echo，实际 %s", receipt.Tool)
	}
	if !strings.HasPrefix(receipt.ArtifactPath, ex.ArtifactDir) {
		t.Fatalf("产物应落在 %s 内：%s", ex.ArtifactDir, receipt.ArtifactPath)
	}
	if !inv.HasTool("echo") {
		t.Fatalf("清单应已更新 echo：%+v", inv.Found)
	}
}

// fakeGoForTest 生成一个在 GOBIN 下创建 echo 产物的假 go。
func fakeGoForTest(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "go")
	script := "#!/bin/sh\nbin=\"${GOBIN:-.}/echo\"\necho '#!/bin/sh' > \"$bin\"\necho 'echo \"$@\"' >> \"$bin\"\necho 'cat' >> \"$bin\"\nchmod +x \"$bin\"\nexit 0\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("写入假 go 失败：%v", err)
	}
	return path
}

// TestCommandUnavailable 验证禁止安装且无工具时返回 unavailable。
func TestCommandUnavailable(t *testing.T) {
	reg := testRegistry()
	ex, inv, _ := newTestExecutor(t, reg)
	ex.AllowProvision = false
	ex.IsRoot = true
	delete(inv.Found, "echohead")
	delete(inv.Found, "echo")
	delete(inv.Found, "echostdin")
	receipt, err := ex.Execute(t.Context(), approvedStep(testCapability))
	if err != nil {
		t.Fatalf("执行失败：%v", err)
	}
	if receipt.Status != "unavailable" {
		t.Fatalf("预期 unavailable，实际 %s", receipt.Status)
	}
}

// TestCommandTimeout 验证超时被标记为 failed。
func TestCommandTimeout(t *testing.T) {
	reg := testRegistry()
	reg.Tools["sleepy"] = &toolbox.ToolSpec{
		Name: "sleepy", Binaries: []string{"sleepy"},
		ArgTemplates: map[string][]string{testCapability: {"{target}"}},
	}
	reg.Capabilities[testCapability] = &toolbox.CapabilityDef{Name: testCapability, Class: toolbox.ClassBaseline, Candidates: []string{"sleepy"}}
	dir := t.TempDir()
	sleepy := filepath.Join(dir, "sleepy")
	if err := os.WriteFile(sleepy, []byte("#!/bin/sh\nsleep 30\n"), 0o755); err != nil {
		t.Fatalf("写入 sleepy 失败：%v", err)
	}
	ex, _, _ := newTestExecutor(t, reg)
	ex.Inventory.Found["sleepy"] = toolbox.FoundTool{Name: "sleepy", Path: sleepy}
	ex.Timeout = 200 * time.Millisecond
	receipt, err := ex.Execute(t.Context(), approvedStep(testCapability))
	if err != nil {
		t.Fatalf("执行失败：%v", err)
	}
	if receipt.Status != "failed" || !strings.Contains(receipt.ErrorZh, "超时") {
		t.Fatalf("预期超时失败，实际 %+v", receipt)
	}
}

// TestCommandCancel 验证上下文取消。
func TestCommandCancel(t *testing.T) {
	reg := testRegistry()
	dir := t.TempDir()
	sleepy := filepath.Join(dir, "sleepy")
	if err := os.WriteFile(sleepy, []byte("#!/bin/sh\nsleep 30\n"), 0o755); err != nil {
		t.Fatalf("写入 sleepy 失败：%v", err)
	}
	reg.Tools["sleepy"] = &toolbox.ToolSpec{Name: "sleepy", Binaries: []string{"sleepy"}, ArgTemplates: map[string][]string{testCapability: {"{target}"}}}
	reg.Capabilities[testCapability] = &toolbox.CapabilityDef{Name: testCapability, Class: toolbox.ClassBaseline, Candidates: []string{"sleepy"}}
	ex, _, _ := newTestExecutor(t, reg)
	ex.Inventory.Found["sleepy"] = toolbox.FoundTool{Name: "sleepy", Path: sleepy}
	ctx, cancel := context.WithCancel(t.Context())
	go func() {
		time.Sleep(100 * time.Millisecond)
		cancel()
	}()
	receipt, err := ex.Execute(ctx, approvedStep(testCapability))
	if err != nil {
		// 上下文取消时 Execute 也可能直接返回取消错误，两种情况都算通过
		if err == context.Canceled {
			return
		}
		t.Fatalf("执行失败：%v", err)
	}
	if receipt.Status != "failed" {
		t.Fatalf("预期取消后 failed，实际 %+v", receipt)
	}
}

// TestExpandPlaceholder 验证占位符展开。
func TestExpandPlaceholder(t *testing.T) {
	step := ApprovedStep{Target: "example.com"}
	got, needsHeader := expandPlaceholder("--url={target}", step)
	if got != "--url=example.com" || needsHeader {
		t.Fatalf("展开错误：%q %v", got, needsHeader)
	}
	got, needsHeader = expandPlaceholder("X-Pentest-Signature: {h_sig}", step)
	if got != "X-Pentest-Signature: {h_sig}" || !needsHeader {
		t.Fatalf("归因头占位符识别错误：%q %v", got, needsHeader)
	}
}

// TestChunkWriterThrottling 验证输出分块的节流、序号递增与上限。
func TestChunkWriterThrottling(t *testing.T) {
	ex := &CommandExecutor{}
	var got []string
	var seqs []int
	ex.OnOutput = func(runID, stepID string, seq int, chunk []byte) {
		if runID != "run-1" || stepID != "step-1" {
			t.Fatalf("回调标识错误：%s %s", runID, stepID)
		}
		got = append(got, string(chunk))
		seqs = append(seqs, seq)
	}
	writer := newChunkWriter(ex, "run-1", "step-1")
	// 写 2000 字节 → 每 512 字节一次分块，共 3 次（512*3=1536），剩余 464 字节待 Finish
	for i := 0; i < 2000; i++ {
		if _, err := writer.Write([]byte("a")); err != nil {
			t.Fatalf("写入失败：%v", err)
		}
	}
	if len(got) != 3 {
		t.Fatalf("预期 3 次分块回调，实际 %d", len(got))
	}
	writer.Finish()
	if len(got) != 4 {
		t.Fatalf("Finish 后预期 4 次分块回调，实际 %d", len(got))
	}
	if len(got[3]) != 464 {
		t.Fatalf("尾部分块长度错误：%d", len(got[3]))
	}
	for i, seq := range seqs {
		if seq != i {
			t.Fatalf("序号不连续：%v", seqs)
		}
	}
	// 超上限后丢弃：继续写入不再回调
	for i := 0; i < chunkFlushBytes*maxChunksPerStep; i++ {
		_, _ = writer.Write([]byte("x"))
	}
	writer.Finish()
	if len(got) > maxChunksPerStep {
		t.Fatalf("分块回调超过上限：%d", len(got))
	}
}
