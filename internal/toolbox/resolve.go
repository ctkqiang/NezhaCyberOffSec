package toolbox

import (
	"fmt"
)

// Options 控制能力解析行为。
type Options struct {
	AllowProvision bool // 允许返回「需自动安装」的选择
	IsRoot         bool // 当前进程是否以 root 运行（决定是否跳过 RequiresRoot 工具）
}

// Choice 是能力解析结果：要么命中已安装工具（Path 非空），
// 要么给出最佳可安装候选（Recipe 非空），要么整体不可用。
type Choice struct {
	Capability string
	Tool       string
	Path       string
	Recipe     *Recipe
	Priority   int
}

// Resolve 把能力解析为具体工具选择。
// 第一轮按候选优先级找已安装工具；未命中时若允许自动安装，
// 第二轮按优先级找第一个带安装配方的候选（跳过需要 root 但当前非 root 的工具）。
func (r *Registry) Resolve(inv *Inventory, capability string, opts Options) (Choice, error) {
	def, ok := r.Capabilities[capability]
	if !ok {
		return Choice{}, fmt.Errorf("%w：%s", ErrCapabilityUnknown, capability)
	}
	if inv == nil {
		inv = &Inventory{}
	}
	for priority, tool := range def.Candidates {
		spec, ok := r.Tools[tool]
		if !ok {
			return Choice{}, fmt.Errorf("%w：能力 %s 的候选工具未注册：%s", ErrCapabilityUnknown, capability, tool)
		}
		if spec.RequiresRoot && !opts.IsRoot {
			continue
		}
		if found, ok := inv.Tool(tool); ok {
			return Choice{Capability: capability, Tool: tool, Path: found.Path, Priority: priority}, nil
		}
	}
	if !opts.AllowProvision {
		return Choice{}, fmt.Errorf("%w：%s", ErrCapabilityUnavailable, capability)
	}
	for priority, tool := range def.Candidates {
		spec, ok := r.Tools[tool]
		if !ok {
			continue
		}
		if spec.RequiresRoot && !opts.IsRoot {
			continue
		}
		if len(spec.Recipes) > 0 {
			recipe := &spec.Recipes[0]
			return Choice{Capability: capability, Tool: tool, Recipe: recipe, Priority: priority}, nil
		}
	}
	return Choice{}, fmt.Errorf("%w：%s", ErrCapabilityUnavailable, capability)
}

// MustResolve 与 Resolve 相同，但失败时返回零值与错误（供调用方统一处理）。
func (r *Registry) MustResolve(inv *Inventory, capability string, allowProvision, isRoot bool) (Choice, error) {
	return r.Resolve(inv, capability, Options{AllowProvision: allowProvision, IsRoot: isRoot})
}
