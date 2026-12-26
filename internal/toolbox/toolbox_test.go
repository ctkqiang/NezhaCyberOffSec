package toolbox

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestDefaultRegistryValid 校验内置目录内部一致性。
func TestDefaultRegistryValid(t *testing.T) {
	reg := DefaultRegistry()
	if err := reg.Validate(); err != nil {
		t.Fatalf("内置注册表校验失败：%v", err)
	}
	if len(reg.CapabilityNames()) < 10 {
		t.Fatalf("内置能力数量异常：%d", len(reg.CapabilityNames()))
	}
}

// TestRegistryValidateCatchesBadCandidate 校验对悬空候选的拒绝。
func TestRegistryValidateCatchesBadCandidate(t *testing.T) {
	reg := DefaultRegistry()
	reg.Capabilities[CapWebProbe] = &CapabilityDef{Name: CapWebProbe, Class: ClassBaseline, Candidates: []string{"不存在的工具"}}
	if err := reg.Validate(); err == nil {
		t.Fatal("预期注册表校验失败（悬空候选），实际通过")
	}
}

// TestRegistryValidateCatchesBadClass 校验对非法危险类别的拒绝。
func TestRegistryValidateCatchesBadClass(t *testing.T) {
	reg := DefaultRegistry()
	reg.Capabilities[CapWebProbe] = &CapabilityDef{Name: CapWebProbe, Class: "毁灭", Candidates: []string{"httpx"}}
	if err := reg.Validate(); err == nil {
		t.Fatal("预期注册表校验失败（非法类别），实际通过")
	}
}

// shim 写入一个可执行脚本，首行输出给定文本。
func shim(t *testing.T, dir, name, output string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	content := "#!/bin/sh\necho '" + output + "'\nexit 0\n"
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatalf("写入 shim 失败：%v", err)
	}
	return path
}

// isolatePATH 把 PATH 指向空目录，隔离本机已安装工具对盘点测试的污染。
func isolatePATH(t *testing.T) {
	t.Helper()
	t.Setenv("PATH", t.TempDir())
}

// TestScanFindsAndVersions 验证盘点能定位工具并读取版本。
func TestScanFindsAndVersions(t *testing.T) {
	isolatePATH(t)
	dir := t.TempDir()
	shim(t, dir, "nmap", "Nmap version 7.95")
	shim(t, dir, "httpx", "httpx v1.6.9")

	reg := DefaultRegistry()
	dis := NewDiscoverer(reg, nil, time.Second)
	dis.ExtraDirs = []string{dir}
	inv, err := dis.Scan(t.Context())
	if err != nil {
		t.Fatalf("盘点失败：%v", err)
	}
	nmap, ok := inv.Tool("nmap")
	if !ok {
		t.Fatal("未定位到 nmap")
	}
	if nmap.Version != "Nmap version 7.95" {
		t.Fatalf("nmap 版本读取错误：%q", nmap.Version)
	}
	if _, ok := inv.Tool("httpx"); !ok {
		t.Fatal("未定位到 httpx")
	}
	missing := inv.MissingTools(reg)
	if len(missing) == 0 {
		t.Fatal("预期存在缺失工具")
	}
	found := false
	for _, name := range missing {
		if name == "pwncamera" {
			found = true
		}
	}
	if !found {
		t.Fatalf("缺失列表未包含 pwncamera：%v", missing)
	}
}

// TestScanProbeFailureStillFinds 验证版本探测失败不影响定位。
func TestScanProbeFailureStillFinds(t *testing.T) {
	isolatePATH(t)
	dir := t.TempDir()
	shim(t, dir, "nmap", "") // 空输出 + 非零退出？脚本仍 exit 0，模拟探测无输出
	reg := DefaultRegistry()
	dis := NewDiscoverer(reg, nil, time.Second)
	dis.ExtraDirs = []string{dir}
	inv, err := dis.Scan(t.Context())
	if err != nil {
		t.Fatalf("盘点失败：%v", err)
	}
	nmap, ok := inv.Tool("nmap")
	if !ok {
		t.Fatal("版本探测无输出时仍应定位到工具")
	}
	if nmap.Version != "" {
		t.Fatalf("预期版本为空，实际 %q", nmap.Version)
	}
}

// TestExtraDirsTakePrecedence 验证额外目录优先于 PATH。
func TestExtraDirsTakePrecedence(t *testing.T) {
	first := t.TempDir()
	second := t.TempDir()
	shim(t, first, "nmap", "来自第一目录")
	shim(t, second, "nmap", "来自第二目录")
	t.Setenv("PATH", second+":"+os.Getenv("PATH"))
	reg := DefaultRegistry()
	dis := NewDiscoverer(reg, nil, time.Second)
	dis.ExtraDirs = []string{first}
	inv, err := dis.Scan(t.Context())
	if err != nil {
		t.Fatalf("盘点失败：%v", err)
	}
	nmap, ok := inv.Tool("nmap")
	if !ok {
		t.Fatal("未定位到 nmap")
	}
	if nmap.Path != filepath.Join(first, "nmap") {
		t.Fatalf("预期优先使用额外目录 %s，实际 %s", first, nmap.Path)
	}
}

// TestInventoryCapabilityViews 验证能力视图统计。
func TestInventoryCapabilityViews(t *testing.T) {
	isolatePATH(t)
	dir := t.TempDir()
	shim(t, dir, "rustscan", "rustscan 2.4.0")
	shim(t, dir, "curl", "curl 8.7.1")
	shim(t, dir, "dig", "DiG 9.10")
	reg := DefaultRegistry()
	dis := NewDiscoverer(reg, nil, time.Second)
	dis.ExtraDirs = []string{dir}
	inv, err := dis.Scan(t.Context())
	if err != nil {
		t.Fatalf("盘点失败：%v", err)
	}
	avail := inv.AvailableCapabilities(reg, false)
	hasPortScan := false
	for _, capName := range avail {
		if capName == CapPortScanTCP {
			hasPortScan = true
		}
	}
	if !hasPortScan {
		t.Fatalf("预期 port_scan_tcp 可用（rustscan 已装），实际：%v", avail)
	}
	prov := inv.ProvisionableCapabilities(reg, false)
	hasXSS := false
	for _, capName := range prov {
		if capName == CapXSSScan {
			hasXSS = true
		}
	}
	if !hasXSS {
		t.Fatalf("预期 xss_scan 可自动安装（dalfox 有配方），实际：%v", prov)
	}
}

// TestResolvePriorityAndFallback 验证解析优先级与回退。
func TestResolvePriorityAndFallback(t *testing.T) {
	reg := DefaultRegistry()
	tests := []struct {
		name           string
		capability     string
		foundTools     []string
		allowProvision bool
		wantTool       string
		wantErr        error
	}{
		{
			name:           "命中最高优先级已装工具",
			capability:     CapPortScanTCP,
			foundTools:     []string{"nmap", "rustscan", "naabu"},
			allowProvision: false,
			wantTool:       "rustscan",
		},
		{
			name:           "回退到第二优先级",
			capability:     CapPortScanTCP,
			foundTools:     []string{"nmap", "naabu"},
			allowProvision: false,
			wantTool:       "nmap",
		},
		{
			name:           "允许安装时给出最佳配方候选",
			capability:     CapXSSScan,
			foundTools:     nil,
			allowProvision: true,
			wantTool:       "dalfox",
		},
		{
			name:           "禁止安装时不可用",
			capability:     CapXSSScan,
			foundTools:     nil,
			allowProvision: false,
			wantErr:        ErrCapabilityUnavailable,
		},
		{
			name:           "未知能力报错",
			capability:     "不存在的能力",
			foundTools:     nil,
			allowProvision: true,
			wantErr:        ErrCapabilityUnknown,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			inv := &Inventory{Found: make(map[string]FoundTool)}
			for _, tool := range tc.foundTools {
				inv.Found[tool] = FoundTool{Name: tool, Path: "/fake/" + tool}
			}
			choice, err := reg.Resolve(inv, tc.capability, Options{AllowProvision: tc.allowProvision, IsRoot: true})
			if tc.wantErr != nil {
				if err == nil {
					t.Fatalf("预期错误 %v，实际成功：%+v", tc.wantErr, choice)
				}
				return
			}
			if err != nil {
				t.Fatalf("解析失败：%v", err)
			}
			if choice.Tool != tc.wantTool {
				t.Fatalf("预期工具 %s，实际 %s", tc.wantTool, choice.Tool)
			}
		})
	}
}

// TestResolveSkipsRootToolsForNonRoot 验证非 root 时跳过 RequiresRoot 工具。
func TestResolveSkipsRootToolsForNonRoot(t *testing.T) {
	reg := DefaultRegistry()
	inv := &Inventory{Found: map[string]FoundTool{
		"nmap": {Name: "nmap", Path: "/fake/nmap"},
	}}
	// 非 root：nmap（RequiresRoot）被跳过 → 回退到同样有配方且不需要 root 的 rustscan（允许安装）
	choice, err := reg.Resolve(inv, CapPortScanTCP, Options{AllowProvision: true, IsRoot: false})
	if err != nil {
		t.Fatalf("解析失败：%v", err)
	}
	if choice.Tool != "rustscan" || choice.Recipe == nil || choice.Path != "" {
		t.Fatalf("预期跳过 nmap 回退到可安装的 rustscan，实际 %+v", choice)
	}
	// 非 root 且禁止安装：无可用工具
	if _, err := reg.Resolve(inv, CapPortScanTCP, Options{AllowProvision: false, IsRoot: false}); err == nil {
		t.Fatal("预期非 root 且禁止安装时解析失败，实际成功")
	}
}
