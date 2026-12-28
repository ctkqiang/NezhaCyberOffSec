package toolbox

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// FoundTool 描述一个已定位的工具。
type FoundTool struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Version string `json:"version"` // 版本探测首行输出（截断），探测失败时为空
}

// Inventory 是一次环境盘点的结果；Found 可能在自动安装后更新，读写需通过方法以保证并发安全。
type Inventory struct {
	mu        sync.RWMutex
	Found     map[string]FoundTool `json:"found"`
	CheckedAt time.Time            `json:"checked_at"`
}

func (inv *Inventory) hasToolLocked(name string) bool {
	if inv == nil || inv.Found == nil {
		return false
	}
	_, ok := inv.Found[name]
	return ok
}

// Tool 返回按规范名定位的工具。
func (inv *Inventory) Tool(name string) (FoundTool, bool) {
	if inv == nil {
		return FoundTool{}, false
	}
	inv.mu.RLock()
	defer inv.mu.RUnlock()
	if inv.Found == nil {
		return FoundTool{}, false
	}
	tool, ok := inv.Found[name]
	return tool, ok
}

// HasTool 报告工具是否可用。
func (inv *Inventory) HasTool(name string) bool {
	_, ok := inv.Tool(name)
	return ok
}

// SetTool 记录或更新一个已定位工具（自动安装完成后调用）。
func (inv *Inventory) SetTool(name string, found FoundTool) {
	if inv == nil {
		return
	}
	inv.mu.Lock()
	defer inv.mu.Unlock()
	if inv.Found == nil {
		inv.Found = make(map[string]FoundTool)
	}
	inv.Found[name] = found
}

// ListTools 返回当前工具清单快照（按名称字典序）。
func (inv *Inventory) ListTools() []FoundTool {
	if inv == nil {
		return []FoundTool{}
	}
	inv.mu.RLock()
	defer inv.mu.RUnlock()
	if len(inv.Found) == 0 {
		return []FoundTool{}
	}
	names := make([]string, 0, len(inv.Found))
	for name := range inv.Found {
		names = append(names, name)
	}
	sortStrings(names)
	out := make([]FoundTool, 0, len(names))
	for _, name := range names {
		out = append(out, inv.Found[name])
	}
	return out
}

// MissingTools 返回注册表中未定位的工具名（按字典序）。
func (inv *Inventory) MissingTools(reg *Registry) []string {
	if inv != nil {
		inv.mu.RLock()
		defer inv.mu.RUnlock()
	}
	var missing []string
	for name := range reg.Tools {
		if !inv.hasToolLocked(name) {
			missing = append(missing, name)
		}
	}
	sortStrings(missing)
	return missing
}

// AvailableCapabilities 返回无需安装即可执行的能力（按字典序）。
func (inv *Inventory) AvailableCapabilities(reg *Registry, isRoot bool) []string {
	if inv != nil {
		inv.mu.RLock()
		defer inv.mu.RUnlock()
	}
	var out []string
	for name, def := range reg.Capabilities {
		for _, tool := range def.Candidates {
			spec, ok := reg.Tools[tool]
			if !ok {
				continue
			}
			if spec.RequiresRoot && !isRoot {
				continue
			}
			if inv.hasToolLocked(tool) {
				out = append(out, name)
				break
			}
		}
	}
	sortStrings(out)
	return out
}

// ProvisionableCapabilities 返回当前不可执行、但可自动安装后执行的能力（按字典序）。
func (inv *Inventory) ProvisionableCapabilities(reg *Registry, isRoot bool) []string {
	if inv != nil {
		inv.mu.RLock()
		defer inv.mu.RUnlock()
	}
	var out []string
	for name, def := range reg.Capabilities {
		already := false
		for _, tool := range def.Candidates {
			spec, ok := reg.Tools[tool]
			if !ok {
				continue
			}
			if spec.RequiresRoot && !isRoot {
				continue
			}
			if inv.hasToolLocked(tool) {
				already = true
				break
			}
		}
		if already {
			continue
		}
		for _, tool := range def.Candidates {
			spec, ok := reg.Tools[tool]
			if !ok {
				continue
			}
			if spec.RequiresRoot && !isRoot {
				continue
			}
			if len(spec.Recipes) > 0 {
				out = append(out, name)
				break
			}
		}
	}
	sortStrings(out)
	return out
}

// Discoverer 扫描环境定位注册表中的工具。
type Discoverer struct {
	Registry     *Registry
	Now          func() time.Time
	ProbeTimeout time.Duration
	ExtraDirs    []string // 额外扫描的目录（如 ~/go/bin、临时前缀），优先于 PATH
}

// NewDiscoverer 构造盘点器；registry 为空时使用内置目录。
func NewDiscoverer(registry *Registry, now func() time.Time, probeTimeout time.Duration) *Discoverer {
	if registry == nil {
		registry = DefaultRegistry()
	}
	if now == nil {
		now = time.Now
	}
	if probeTimeout <= 0 {
		probeTimeout = 5 * time.Second
	}
	return &Discoverer{Registry: registry, Now: now, ProbeTimeout: probeTimeout}
}

// DefaultExtraDirs 返回本机常见工具目录（不存在的目录会被跳过）。
func DefaultExtraDirs() []string {
	var dirs []string
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, "go", "bin"))
		dirs = append(dirs, filepath.Join(home, ".local", "bin"))
	}
	dirs = append(dirs,
		"/usr/local/bin",
		"/usr/local/sbin",
		"/opt/homebrew/bin",
		"/opt/homebrew/sbin",
		"/opt/metasploit-framework/bin",
	)
	return dirs
}

// Scan 执行一次盘点：对注册表中每个工具，依次在额外目录与 PATH 中查找候选二进制并探测版本。
// 探测失败不影响定位结果（版本留空）。
func (d *Discoverer) Scan(ctx context.Context) (*Inventory, error) {
	inv := &Inventory{Found: make(map[string]FoundTool), CheckedAt: d.Now().UTC()}
	for name, spec := range d.Registry.Tools {
		path, found := locate(d.ExtraDirs, spec.Binaries)
		if !found {
			continue
		}
		version := probeVersion(ctx, path, spec.ProbeArgs, d.ProbeTimeout)
		inv.Found[name] = FoundTool{Name: name, Path: path, Version: version}
	}
	return inv, nil
}

// locate 依次在额外目录与 PATH 中查找第一个可执行的候选二进制。
func locate(extraDirs []string, names []string) (string, bool) {
	for _, dir := range extraDirs {
		for _, name := range names {
			candidate := filepath.Join(dir, name)
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
				return candidate, true
			}
		}
	}
	for _, name := range names {
		if path, err := exec.LookPath(name); err == nil && path != "" {
			return path, true
		}
	}
	return "", false
}

// probeVersion 用注册表参数探测版本，返回首行输出（去除首尾空白并截断到 200 字符）。
func probeVersion(ctx context.Context, path string, args []string, timeout time.Duration) string {
	if len(args) == 0 {
		return ""
	}
	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(probeCtx, path, args...)
	out, err := cmd.CombinedOutput()
	if err != nil && !errors.Is(err, context.DeadlineExceeded) && len(out) == 0 {
		return ""
	}
	first := strings.SplitN(string(out), "\n", 2)[0]
	first = strings.TrimSpace(first)
	const maxVersion = 200
	if len(first) > maxVersion {
		first = first[:maxVersion]
	}
	return first
}

// sortStrings 本地排序辅助（避免直接依赖 sort 的隐式状态）。
func sortStrings(items []string) {
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && items[j] < items[j-1]; j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
}
