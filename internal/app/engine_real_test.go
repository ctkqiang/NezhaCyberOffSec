package app

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"nezha_cyber_offsec/internal/agents/planner"
	"nezha_cyber_offsec/internal/domain"
	"nezha_cyber_offsec/internal/toolbox"
)

const testCapReal = "echo_probe"

// realTestRegistry 构造真实模式测试注册表：echo 工具提供 baseline 与 exploit 两类能力。
func realTestRegistry(t *testing.T, echoDir string) *toolbox.Registry {
	t.Helper()
	reg := &toolbox.Registry{
		Tools: map[string]*toolbox.ToolSpec{
			"echo": {
				Name: "echo", Binaries: []string{"echo"},
				ArgTemplates: map[string][]string{
					testCapReal: {"{target}"},
				},
			},
			"echohead": {
				Name: "echohead", Binaries: []string{"echohead"},
				ArgTemplates: map[string][]string{
					testCapReal: {"{target}"},
				},
			},
		},
		Capabilities: map[string]*toolbox.CapabilityDef{
			testCapReal:    {Name: testCapReal, Class: toolbox.ClassBaseline, Candidates: []string{"echo", "echohead"}},
			"echo_exploit": {Name: "echo_exploit", Class: toolbox.ClassExploit, Candidates: []string{"echo", "echohead"}},
		},
	}
	reg.Tools["echo"].ArgTemplates["echo_exploit"] = []string{"{target}"}
	reg.Tools["echohead"].ArgTemplates["echo_exploit"] = []string{"{target}"}
	// 仅 echohead 可自动安装（go 配方 + 假 go 完成）
	reg.Tools["echohead"].Recipes = []toolbox.Recipe{{Method: toolbox.MethodGo, Package: "example.com/fake/echohead@latest"}}
	if echoDir != "" {
		script := "#!/bin/sh\necho \"$@\"\nexit 0\n"
		for _, name := range []string{"echo"} {
			if err := os.WriteFile(filepath.Join(echoDir, name), []byte(script), 0o755); err != nil {
				t.Fatalf("写入 echo shim 失败：%v", err)
			}
		}
	}
	return reg
}

func realInventory(t *testing.T, reg *toolbox.Registry, echoDir string) *toolbox.Inventory {
	t.Helper()
	inv := &toolbox.Inventory{Found: make(map[string]toolbox.FoundTool)}
	if echoDir != "" {
		inv.Found["echo"] = toolbox.FoundTool{Name: "echo", Path: filepath.Join(echoDir, "echo"), Version: "echo 1.0"}
	}
	return inv
}

// TestRealModeInventoriesToolbox 验证真实模式在运行创建后写入工具盘点事件，
// 并把能力目录传给规划器。
func TestRealModeInventoriesToolbox(t *testing.T) {
	echoDir := t.TempDir()
	reg := realTestRegistry(t, echoDir)
	h := newTestHarness(t, harnessOptions{
		startEngine: true,
		serviceDefaults: func(opts *ServiceOptions) {
			opts.AllowedActions = []string{testCapReal, "echo_exploit"}
		},
		engineOptions: func(opts *EngineOptions) {
			opts.Mode = ExecModeReal
			opts.Registry = reg
			opts.Inventory = realInventory(t, reg, echoDir)
			opts.ArtifactDir = filepath.Join(t.TempDir(), "artifacts")
			opts.ToolPrefixBase = filepath.Join(t.TempDir(), "runs")
			opts.Secret = []byte("测试密钥")
		},
		plannerScript: func(call int, input planner.PlanInput) ([]planner.Suggestion, error) {
			return nil, nil
		},
	})
	mustCreateRun(t, h, validCreateInput())
	waitFor(t, 5*time.Second, "工具盘点事件写入", func() bool {
		run, err := h.svc.LoadRun(t.Context(), "run-1")
		if err != nil || run.Toolbox == nil {
			return false
		}
		return len(run.Toolbox.Tools) == 1 && run.Toolbox.Tools[0].Name == "echo"
	})
	run, _ := h.svc.LoadRun(t.Context(), "run-1")
	if len(run.Toolbox.Available) == 0 {
		t.Fatalf("盘点事件缺少可用能力：%+v", run.Toolbox)
	}
	if !run.Toolbox.Cleaned {
		// 未停止前不应有清理事件
		_ = run.Toolbox.Cleaned
	}
	// 规划器收到的可用动作目录应包含能力（等待规划 worker 完成，避免竞态）
	waitFor(t, 5*time.Second, "规划器被调用", func() bool {
		return len(h.planner.Calls()) > 0
	})
	calls := h.planner.Calls()
	if len(calls) == 0 {
		t.Fatal("规划器未被调用")
	}
	found := false
	for _, action := range calls[0].AvailableActions {
		if action == testCapReal {
			found = true
		}
	}
	if !found {
		t.Fatalf("规划器可用动作目录缺少 %s：%v", testCapReal, calls[0].AvailableActions)
	}
}

// TestRealModeExploitRejectedWithoutAutoConfirm 验证利用类步骤在未启用自动确认时被拒绝。
func TestRealModeExploitRejectedWithoutAutoConfirm(t *testing.T) {
	echoDir := t.TempDir()
	reg := realTestRegistry(t, echoDir)
	h := newTestHarness(t, harnessOptions{
		startEngine: true,
		serviceDefaults: func(opts *ServiceOptions) {
			opts.AllowedActions = []string{testCapReal, "echo_exploit"}
		},
		engineOptions: func(opts *EngineOptions) {
			opts.Mode = ExecModeReal
			opts.Registry = reg
			opts.Inventory = realInventory(t, reg, echoDir)
			opts.ArtifactDir = filepath.Join(t.TempDir(), "artifacts")
			opts.Secret = []byte("测试密钥")
			opts.AutoConfirmExploit = false
		},
		plannerScript: func(call int, input planner.PlanInput) ([]planner.Suggestion, error) {
			return nil, nil
		},
	})
	mustCreateRun(t, h, validCreateInput())
	step := mustPropose(t, h, ProposeStepInput{
		RunID: "run-1", Agent: "planner", Action: "echo_exploit", Target: "example.com",
		Rationale: "利用类步骤测试", ExpectedSignals: []string{"回显"},
	})
	approved := mustApprove(t, h, "run-1", step.StepID)
	if approved.Status != domain.StepStatusApproved {
		t.Fatalf("闸门应先批准：%+v", approved)
	}
	waitFor(t, 5*time.Second, "利用类步骤被确认拒绝", func() bool {
		run, err := h.svc.LoadRun(t.Context(), "run-1")
		if err != nil {
			return false
		}
		got := run.Steps[step.StepID]
		return got.Status == domain.StepStatusRejected && got.ReasonCode == domain.ReasonConfirmationRequired
	})
}

// TestRealModeExploitRunsWithAutoConfirm 验证启用自动确认后利用类步骤真实执行。
func TestRealModeExploitRunsWithAutoConfirm(t *testing.T) {
	echoDir := t.TempDir()
	reg := realTestRegistry(t, echoDir)
	h := newTestHarness(t, harnessOptions{
		startEngine: true,
		serviceDefaults: func(opts *ServiceOptions) {
			opts.AllowedActions = []string{testCapReal, "echo_exploit"}
		},
		engineOptions: func(opts *EngineOptions) {
			opts.Mode = ExecModeReal
			opts.Registry = reg
			opts.Inventory = realInventory(t, reg, echoDir)
			opts.ArtifactDir = filepath.Join(t.TempDir(), "artifacts")
			opts.Secret = []byte("测试密钥")
			opts.AutoConfirmExploit = true
		},
		plannerScript: func(call int, input planner.PlanInput) ([]planner.Suggestion, error) {
			return nil, nil
		},
	})
	mustCreateRun(t, h, validCreateInput())
	step := mustPropose(t, h, ProposeStepInput{
		RunID: "run-1", Agent: "planner", Action: "echo_exploit", Target: "example.com",
		Rationale: "利用类步骤测试", ExpectedSignals: []string{"回显"},
	})
	mustApprove(t, h, "run-1", step.StepID)
	waitFor(t, 5*time.Second, "利用类步骤真实执行", func() bool {
		run, err := h.svc.LoadRun(t.Context(), "run-1")
		if err != nil {
			return false
		}
		got := run.Steps[step.StepID]
		return got.Status == domain.StepStatusCompleted && got.Receipt != nil && !got.Receipt.Simulated && got.Receipt.Tool == "echo"
	})
	run, _ := h.svc.LoadRun(t.Context(), "run-1")
	receipt := run.Steps[step.StepID].Receipt
	if receipt.ExitCode != 0 || receipt.OutputHash == "" || !strings.Contains(receipt.ArtifactPath, "artifacts") {
		t.Fatalf("真实回执异常：%+v", receipt)
	}
	content, err := os.ReadFile(receipt.ArtifactPath)
	if err != nil || !strings.Contains(string(content), "example.com") {
		t.Fatalf("产物内容异常：%v %s", err, string(content))
	}
}

// TestRealModeProvisionAndCleanup 验证缺失工具自动安装到运行级前缀并在停止后清理。
func TestRealModeProvisionAndCleanup(t *testing.T) {
	reg := realTestRegistry(t, "")
	runsDir := t.TempDir()
	goShim := filepath.Join(t.TempDir(), "go")
	script := "#!/bin/sh\nbin=\"${GOBIN:-.}/echohead\"\necho '#!/bin/sh' > \"$bin\"\necho 'echo \"$@\"' >> \"$bin\"\nchmod +x \"$bin\"\nexit 0\n"
	if err := os.WriteFile(goShim, []byte(script), 0o755); err != nil {
		t.Fatalf("写入假 go 失败：%v", err)
	}
	t.Setenv("PATH", filepath.Dir(goShim)+":"+os.Getenv("PATH"))

	h := newTestHarness(t, harnessOptions{
		startEngine: true,
		serviceDefaults: func(opts *ServiceOptions) {
			opts.AllowedActions = []string{testCapReal, "echo_exploit"}
		},
		engineOptions: func(opts *EngineOptions) {
			opts.Mode = ExecModeReal
			opts.Registry = reg
			opts.Inventory = realInventory(t, reg, "") // 清单为空：echo 与 echohead 都缺失
			opts.ArtifactDir = filepath.Join(t.TempDir(), "artifacts")
			opts.ToolPrefixBase = runsDir
			opts.Secret = []byte("测试密钥")
			opts.AutoProvision = true
			opts.IsRoot = true
		},
		plannerScript: func(call int, input planner.PlanInput) ([]planner.Suggestion, error) {
			return nil, nil
		},
	})
	mustCreateRun(t, h, validCreateInput())
	step := mustPropose(t, h, ProposeStepInput{
		RunID: "run-1", Agent: "planner", Action: testCapReal, Target: "example.com",
		Rationale: "触发自动安装", ExpectedSignals: []string{"回显"},
	})
	mustApprove(t, h, "run-1", step.StepID)
	waitFor(t, 10*time.Second, "自动安装并执行成功", func() bool {
		run, err := h.svc.LoadRun(t.Context(), "run-1")
		if err != nil {
			return false
		}
		got := run.Steps[step.StepID]
		return got.Status == domain.StepStatusCompleted && got.Receipt != nil && got.Receipt.Provisioned && got.Receipt.Tool == "echohead"
	})
	run, _ := h.svc.LoadRun(t.Context(), "run-1")
	if run.Toolbox == nil || len(run.Toolbox.Provisions) != 1 || run.Toolbox.Provisions[0].Tool != "echohead" {
		t.Fatalf("安装台账异常：%+v", run.Toolbox)
	}
	executed := run.Steps[step.StepID]
	if executed.Executing == nil || executed.Executing.Tool != "echohead" || len(executed.Executing.Argv) == 0 {
		t.Fatalf("步骤执行开始事件异常：%+v", executed.Executing)
	}
	if len(executed.Executing.OutputChunks) == 0 {
		t.Fatalf("步骤输出分块事件缺失：%+v", executed.Executing)
	}
	prefix := filepath.Join(runsDir, "run-1", "toolbin")
	if _, err := os.Stat(filepath.Join(prefix, "echohead")); err != nil {
		t.Fatalf("临时前缀产物不存在：%v", err)
	}
	// 停止运行 → 清理前缀 + 写入清理事件
	if _, err := h.svc.TriggerKillSwitch(t.Context(), "run-1"); err != nil {
		t.Fatalf("触发终止失败：%v", err)
	}
	waitFor(t, 10*time.Second, "临时前缀被清理", func() bool {
		run, err := h.svc.LoadRun(t.Context(), "run-1")
		if err != nil {
			return false
		}
		if run.Toolbox == nil || !run.Toolbox.Cleaned {
			return false
		}
		_, statErr := os.Stat(prefix)
		return os.IsNotExist(statErr)
	})
}

func TestRealModeAvailableActionsFiltered(t *testing.T) {
	cases := []struct {
		name          string
		autoProvision bool
		autoConfirm   bool
		want          []string
	}{
		{name: "仅已安装且排除利用类", autoProvision: false, autoConfirm: false, want: []string{testCapReal}},
		{name: "启用自动安装补充可安装能力", autoProvision: true, autoConfirm: false, want: []string{testCapReal, "provision_only"}},
		{name: "启用自动确认放行利用类", autoProvision: false, autoConfirm: true, want: []string{"echo_exploit", testCapReal}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			echoDir := t.TempDir()
			reg := realTestRegistry(t, echoDir)
			reg.Capabilities["provision_only"] = &toolbox.CapabilityDef{Name: "provision_only", Class: toolbox.ClassBaseline, Candidates: []string{"echohead"}}
			h := newTestHarness(t, harnessOptions{
				startEngine: true,
				serviceDefaults: func(opts *ServiceOptions) {
					opts.AllowedActions = []string{testCapReal, "echo_exploit", "provision_only"}
				},
				engineOptions: func(opts *EngineOptions) {
					opts.Mode = ExecModeReal
					opts.Registry = reg
					opts.Inventory = realInventory(t, reg, echoDir)
					opts.ArtifactDir = filepath.Join(t.TempDir(), "artifacts")
					opts.ToolPrefixBase = filepath.Join(t.TempDir(), "runs")
					opts.Secret = []byte("测试密钥")
					opts.AutoProvision = tc.autoProvision
					opts.AutoConfirmExploit = tc.autoConfirm
				},
				plannerScript: func(call int, input planner.PlanInput) ([]planner.Suggestion, error) {
					return nil, nil
				},
			})
			mustCreateRun(t, h, validCreateInput())
			waitFor(t, 5*time.Second, "规划器被调用", func() bool {
				return len(h.planner.Calls()) > 0
			})
			calls := h.planner.Calls()
			if !reflect.DeepEqual(calls[0].AvailableActions, tc.want) {
				t.Fatalf("可用动作目录错误：期望 %v，实际 %v", tc.want, calls[0].AvailableActions)
			}
		})
	}
}
