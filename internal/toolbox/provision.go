package toolbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Provisioned 记录一次成功的自动安装。
type Provisioned struct {
	Tool   string `json:"tool"`
	Method string `json:"method"`
	Pkg    string `json:"pkg"`
	Prefix string `json:"prefix"`
	Path   string `json:"path"`
}

// Provisioner 把缺失的工具安装到临时前缀，任务结束后由 Cleanup 整体删除。
// 绝不执行 shell 字符串：所有安装动作都是固定参数列表的直接进程调用。
type Provisioner struct {
	Registry *Registry
	Prefix   string // 临时前缀目录（如 data/runs/<run_id>/toolbin）

	GoBin   string // go 可执行文件（空则从 PATH 查找）
	PyBin   string // python3 可执行文件（空则从 PATH 查找）
	BrewBin string // brew 可执行文件（空则从 PATH 查找）

	GitHubAPI string // GitHub API 基地址（默认 https://api.github.com，测试可指向本地服务）

	DefaultTimeout time.Duration // 单次安装超时（默认 15 分钟）

	mu            sync.Mutex
	brewInstalled map[string]bool // 本次通过 brew 安装的公式（Cleanup 时卸载）
}

// NewProvisioner 构造安装器；registry 为空时使用内置目录。
func NewProvisioner(registry *Registry, prefix string) *Provisioner {
	if registry == nil {
		registry = DefaultRegistry()
	}
	return &Provisioner{
		Registry:       registry,
		Prefix:         prefix,
		DefaultTimeout: 15 * time.Minute,
		brewInstalled:  make(map[string]bool),
	}
}

// resolveBin 返回指定命令路径；未显式配置时从 PATH 查找。
func (p *Provisioner) resolveBin(explicit, name string) (string, error) {
	if explicit != "" {
		return explicit, nil
	}
	path, err := exec.LookPath(name)
	if err != nil {
		return "", fmt.Errorf("未找到 %s 命令，无法自动安装：%w", name, err)
	}
	return path, nil
}

// Provision 按注册表配方自动安装工具并返回定位结果。
func (p *Provisioner) Provision(ctx context.Context, tool string) (FoundTool, error) {
	spec, ok := p.Registry.Tool(tool)
	if !ok {
		return FoundTool{}, fmt.Errorf("%w：%s", ErrToolMissing, tool)
	}
	if len(spec.Recipes) == 0 {
		return FoundTool{}, fmt.Errorf("%w：%s", ErrNoRecipe, tool)
	}
	var lastErr error
	for _, recipe := range spec.Recipes {
		if err := p.provisionOne(ctx, spec, recipe); err != nil {
			lastErr = err
			continue
		}
		path, err := p.locateInstalled(spec, recipe)
		if err != nil {
			lastErr = err
			continue
		}
		return FoundTool{Name: tool, Path: path, Version: ""}, nil
	}
	if lastErr == nil {
		lastErr = errors.New("所有安装配方均未成功")
	}
	return FoundTool{}, fmt.Errorf("%w：%s：%v", ErrProvisionFailed, tool, lastErr)
}

// provisionOne 执行单个配方。
func (p *Provisioner) provisionOne(ctx context.Context, spec *ToolSpec, recipe Recipe) error {
	switch recipe.Method {
	case MethodGo:
		return p.provisionGo(ctx, spec, recipe)
	case MethodPip:
		return p.provisionPip(ctx, spec, recipe)
	case MethodBrew:
		return p.provisionBrew(ctx, recipe)
	case MethodGithubRelease:
		return p.provisionRelease(ctx, spec, recipe)
	default:
		return fmt.Errorf("未知安装方法：%s", recipe.Method)
	}
}

// provisionGo 通过 GOBIN=前缀 的 go install 安装。
func (p *Provisioner) provisionGo(ctx context.Context, spec *ToolSpec, recipe Recipe) error {
	goBin, err := p.resolveBin(p.GoBin, "go")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(p.Prefix, 0o755); err != nil {
		return fmt.Errorf("创建临时前缀失败：%w", err)
	}
	runCtx, cancel := context.WithTimeout(ctx, p.DefaultTimeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, goBin, "install", recipe.Package)
	cmd.Env = append(os.Environ(), "GOBIN="+p.Prefix)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("go install %s 失败：%v：%s", recipe.Package, err, tailOutput(out))
	}
	if recipe.BinaryRename != "" {
		base := packageBinaryName(recipe.Package)
		src := filepath.Join(p.Prefix, base)
		dst := filepath.Join(p.Prefix, recipe.BinaryRename)
		if src != dst {
			if err := os.Rename(src, dst); err != nil {
				return fmt.Errorf("重命名产物 %s 失败：%w", base, err)
			}
		}
	}
	return nil
}

// provisionPip 通过独立 venv 安装 Python 工具，产物在 prefix/venv/bin。
func (p *Provisioner) provisionPip(ctx context.Context, spec *ToolSpec, recipe Recipe) error {
	pyBin, err := p.resolveBin(p.PyBin, "python3")
	if err != nil {
		return err
	}
	venvDir := filepath.Join(p.Prefix, "venv")
	if err := os.MkdirAll(p.Prefix, 0o755); err != nil {
		return fmt.Errorf("创建临时前缀失败：%w", err)
	}
	runCtx, cancel := context.WithTimeout(ctx, p.DefaultTimeout)
	defer cancel()
	create := exec.CommandContext(runCtx, pyBin, "-m", "venv", venvDir)
	if out, err := create.CombinedOutput(); err != nil {
		return fmt.Errorf("创建 venv 失败：%v：%s", err, tailOutput(out))
	}
	pipBin := filepath.Join(venvDir, "bin", "pip")
	if _, err := os.Stat(pipBin); err != nil {
		pipBin = filepath.Join(venvDir, "Scripts", "pip.exe")
	}
	install := exec.CommandContext(runCtx, pipBin, "install", "--disable-pip-version-check", "--quiet", recipe.Package)
	if out, err := install.CombinedOutput(); err != nil {
		return fmt.Errorf("pip install %s 失败：%v：%s", recipe.Package, err, tailOutput(out))
	}
	return nil
}

// provisionBrew 通过 Homebrew 安装；记录公式名供 Cleanup 卸载。
func (p *Provisioner) provisionBrew(ctx context.Context, recipe Recipe) error {
	brewBin, err := p.resolveBin(p.BrewBin, "brew")
	if err != nil {
		return err
	}
	runCtx, cancel := context.WithTimeout(ctx, p.DefaultTimeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, brewBin, "install", recipe.Package)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("brew install %s 失败：%v：%s", recipe.Package, err, tailOutput(out))
	}
	p.mu.Lock()
	p.brewInstalled[recipe.Package] = true
	p.mu.Unlock()
	return nil
}

// provisionRelease 从 GitHub Releases 下载匹配资产到临时前缀。
func (p *Provisioner) provisionRelease(ctx context.Context, spec *ToolSpec, recipe Recipe) error {
	if recipe.AssetMatch == "" {
		return fmt.Errorf("github_release 配方缺少资产匹配正则：%s", recipe.Package)
	}
	match, err := regexp.Compile(recipe.AssetMatch)
	if err != nil {
		return fmt.Errorf("资产匹配正则无效：%w", err)
	}
	parts := strings.Split(recipe.Package, "/")
	if len(parts) != 2 {
		return fmt.Errorf("github_release 配方仓库格式无效：%s", recipe.Package)
	}
	apiBase := p.GitHubAPI
	if apiBase == "" {
		apiBase = "https://api.github.com"
	}
	apiURL := fmt.Sprintf("%s/repos/%s/releases/latest", apiBase, recipe.Package)
	runCtx, cancel := context.WithTimeout(ctx, p.DefaultTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(runCtx, http.MethodGet, apiURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("查询 %s 最新版本失败：%w", recipe.Package, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("查询 %s 最新版本失败：HTTP %d", recipe.Package, resp.StatusCode)
	}
	var release struct {
		Assets []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&release); err != nil {
		return fmt.Errorf("解析 %s 发布信息失败：%w", recipe.Package, err)
	}
	var assetName, assetURL string
	for _, asset := range release.Assets {
		if match.MatchString(asset.Name) {
			assetName = asset.Name
			assetURL = asset.BrowserDownloadURL
			break
		}
	}
	if assetURL == "" {
		return fmt.Errorf("%s 没有匹配 %q 的发布资产", recipe.Package, recipe.AssetMatch)
	}
	if strings.HasSuffix(assetName, ".tar.gz") || strings.HasSuffix(assetName, ".zip") {
		return fmt.Errorf("暂不支持压缩包发布资产：%s", assetName)
	}
	if err := os.MkdirAll(p.Prefix, 0o755); err != nil {
		return fmt.Errorf("创建临时前缀失败：%w", err)
	}
	download, err := http.NewRequestWithContext(runCtx, http.MethodGet, assetURL, nil)
	if err != nil {
		return err
	}
	dlResp, err := http.DefaultClient.Do(download)
	if err != nil {
		return fmt.Errorf("下载 %s 失败：%w", assetName, err)
	}
	defer dlResp.Body.Close()
	if dlResp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载 %s 失败：HTTP %d", assetName, dlResp.StatusCode)
	}
	dest := filepath.Join(p.Prefix, spec.Name)
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return fmt.Errorf("写入 %s 失败：%w", dest, err)
	}
	if _, err := io.Copy(out, dlResp.Body); err != nil {
		out.Close()
		return fmt.Errorf("写入 %s 失败：%w", dest, err)
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("写入 %s 失败：%w", dest, err)
	}
	return nil
}

// locateInstalled 安装后重新定位产物路径。
func (p *Provisioner) locateInstalled(spec *ToolSpec, recipe Recipe) (string, error) {
	names := spec.Binaries
	if recipe.BinaryRename != "" {
		names = append([]string{recipe.BinaryRename}, names...)
	}
	if path, ok := locate([]string{p.Prefix, filepath.Join(p.Prefix, "venv", "bin"), filepath.Join(p.Prefix, "venv", "Scripts")}, names); ok {
		return path, nil
	}
	return "", fmt.Errorf("安装完成但未找到产物：%s", spec.Name)
}

// Cleanup 删除临时前缀并卸载本次通过 brew 安装的公式。
// 只清理自己安装的内容，绝不触碰系统原有的包。
func (p *Provisioner) Cleanup(ctx context.Context) error {
	var errs []error
	if err := os.RemoveAll(p.Prefix); err != nil {
		errs = append(errs, fmt.Errorf("删除临时前缀失败：%w", err))
	}
	p.mu.Lock()
	formulas := make([]string, 0, len(p.brewInstalled))
	for formula := range p.brewInstalled {
		formulas = append(formulas, formula)
	}
	p.mu.Unlock()
	sortStrings(formulas)
	for _, formula := range formulas {
		if err := p.uninstallBrew(ctx, formula); err != nil {
			errs = append(errs, err)
		} else {
			p.mu.Lock()
			delete(p.brewInstalled, formula)
			p.mu.Unlock()
		}
	}
	return errors.Join(errs...)
}

// uninstallBrew 卸载单个公式；公式本就不存在时视为成功。
func (p *Provisioner) uninstallBrew(ctx context.Context, formula string) error {
	brewBin, err := p.resolveBin(p.BrewBin, "brew")
	if err != nil {
		return fmt.Errorf("卸载 %s 失败：%w", formula, err)
	}
	runCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(runCtx, brewBin, "uninstall", formula)
	out, err := cmd.CombinedOutput()
	if err != nil {
		text := strings.ToLower(string(out))
		if strings.Contains(text, "not installed") {
			return nil
		}
		return fmt.Errorf("brew uninstall %s 失败：%v：%s", formula, err, tailOutput(out))
	}
	return nil
}

// packageBinaryName 从 go 包路径推导产物名：取最后一个路径元素并去掉 @version。
func packageBinaryName(pkg string) string {
	pkg = strings.SplitN(pkg, "@", 2)[0]
	parts := strings.Split(pkg, "/")
	return parts[len(parts)-1]
}

// tailOutput 截断命令输出用于错误信息（最多 300 字符）。
func tailOutput(out []byte) string {
	text := strings.TrimSpace(string(out))
	const maxOut = 300
	if len(text) > maxOut {
		text = text[len(text)-maxOut:]
	}
	return text
}
