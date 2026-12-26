package toolbox

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeGo 生成一个模拟 go 的脚本：在 GOBIN 下创建指定产物。
func fakeGo(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, "go")
	script := `#!/bin/sh
# 模拟 go install：在 GOBIN 下创建包名对应产物
for arg in "$@"; do
  case "$arg" in
    *@*) pkg="${arg%%@*}" ;;
    *) pkg="$arg" ;;
  esac
done
base="${pkg##*/}"
bin="${GOBIN:-.}/$base"
echo '#!/bin/sh' > "$bin"
echo "echo fake $base 1.0" >> "$bin"
chmod +x "$bin"
exit 0
`
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("写入假 go 失败：%v", err)
	}
	return path
}

// fakePython3 生成一个模拟 python3 的脚本：-m venv 创建 venv 目录并在 bin 下放产物。
func fakePython3(t *testing.T, dir string, binaryName string) string {
	t.Helper()
	path := filepath.Join(dir, "python3")
	script := `#!/bin/sh
if [ "$1" = "-m" ] && [ "$2" = "venv" ]; then
  mkdir -p "$3/bin"
  bin="$3/bin/` + binaryName + `"
  echo '#!/bin/sh' > "$bin"
  echo "echo fake ` + binaryName + ` 2.0" >> "$bin"
  chmod +x "$bin"
  pip="$3/bin/pip"
  echo '#!/bin/sh' > "$pip"
  echo 'exit 0' >> "$pip"
  chmod +x "$pip"
  exit 0
fi
exit 0
`
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("写入假 python3 失败：%v", err)
	}
	return path
}

// fakeBrew 生成一个模拟 brew 的脚本：记录 install/uninstall 到日志文件。
func fakeBrew(t *testing.T, dir string, logPath *string) string {
	t.Helper()
	path := filepath.Join(dir, "brew")
	script := `#!/bin/sh
LOG="` + *logPath + `"
case "$1" in
  install) echo "install $2" >> "$LOG"; exit 0 ;;
  uninstall) echo "uninstall $2" >> "$LOG"; exit 0 ;;
esac
exit 0
`
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("写入假 brew 失败：%v", err)
	}
	return path
}

// TestProvisionGo 验证 go 配方安装与产物定位。
func TestProvisionGo(t *testing.T) {
	dir := t.TempDir()
	reg := DefaultRegistry()
	prefix := filepath.Join(t.TempDir(), "toolbin")
	provisioner := NewProvisioner(reg, prefix)
	provisioner.GoBin = fakeGo(t, dir)

	found, err := provisioner.Provision(t.Context(), "waybackurls")
	if err != nil {
		t.Fatalf("安装失败：%v", err)
	}
	if found.Name != "waybackurls" || found.Path == "" {
		t.Fatalf("产物定位异常：%+v", found)
	}
	if !strings.HasPrefix(found.Path, prefix) {
		t.Fatalf("产物应落在临时前缀内：%s", found.Path)
	}
	// 重命名配方：QianKunQuan → qiankunquan
	found2, err := provisioner.Provision(t.Context(), "qiankunquan")
	if err != nil {
		t.Fatalf("安装 qiankunquan 失败：%v", err)
	}
	if !strings.HasSuffix(found2.Path, "qiankunquan") {
		t.Fatalf("预期重命名产物 qiankunquan，实际 %s", found2.Path)
	}
}

// TestProvisionPip 验证 pip 配方安装与 venv 产物定位。
func TestProvisionPip(t *testing.T) {
	dir := t.TempDir()
	reg := DefaultRegistry()
	prefix := filepath.Join(t.TempDir(), "toolbin")
	provisioner := NewProvisioner(reg, prefix)
	provisioner.PyBin = fakePython3(t, dir, "arjun")

	found, err := provisioner.Provision(t.Context(), "arjun")
	if err != nil {
		t.Fatalf("安装失败：%v", err)
	}
	if !strings.Contains(found.Path, filepath.Join("venv", "bin", "arjun")) {
		t.Fatalf("预期 venv 产物路径，实际 %s", found.Path)
	}
}

// TestProvisionBrewAndCleanup 验证 brew 安装被记录并在清理时卸载。
func TestProvisionBrewAndCleanup(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "brew.log")
	reg := DefaultRegistry()
	prefix := filepath.Join(t.TempDir(), "toolbin")
	provisioner := NewProvisioner(reg, prefix)
	provisioner.BrewBin = fakeBrew(t, dir, &logPath)

	if _, err := provisioner.Provision(t.Context(), "rustscan"); err != nil {
		t.Fatalf("安装失败：%v", err)
	}
	if err := provisioner.Cleanup(t.Context()); err != nil {
		t.Fatalf("清理失败：%v", err)
	}
	log, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("读取 brew 日志失败：%v", err)
	}
	text := string(log)
	if !strings.Contains(text, "install rustscan") || !strings.Contains(text, "uninstall rustscan") {
		t.Fatalf("预期 install 与 uninstall 均被记录，实际：%q", text)
	}
	if _, err := os.Stat(prefix); !os.IsNotExist(err) {
		t.Fatalf("预期临时前缀已删除，实际仍存在")
	}
}

// TestProvisionRelease 验证 GitHub Release 下载配方。
func TestProvisionRelease(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/repos/o/r/releases/latest":
			w.Header().Set("Content-Type", "application/json")
			body := `{"assets":[{"name":"tool_v1.2.3_linux_amd64.tar.gz","browser_download_url":"` + server.URL + `/dl.gz"},{"name":"tool_v1.2.3_darwin_arm64","browser_download_url":"` + server.URL + `/dl"}]}`
			_, _ = w.Write([]byte(body))
		case r.URL.Path == "/dl":
			_, _ = w.Write([]byte("#!/bin/sh\necho released\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	reg := DefaultRegistry()
	reg.Tools["rustscan"] = &ToolSpec{
		Name: "rustscan", Binaries: []string{"rustscan"}, ProbeArgs: []string{"--version"},
		Recipes: []Recipe{{Method: MethodGithubRelease, Package: "o/r", AssetMatch: `_darwin_arm64$`}},
	}
	prefix := filepath.Join(t.TempDir(), "toolbin")
	provisioner := NewProvisioner(reg, prefix)
	provisioner.GitHubAPI = server.URL
	found, err := provisioner.Provision(t.Context(), "rustscan")
	if err != nil {
		t.Fatalf("安装失败：%v", err)
	}
	if !strings.HasSuffix(found.Path, "rustscan") {
		t.Fatalf("预期产物 rustscan，实际 %s", found.Path)
	}
	info, err := os.Stat(found.Path)
	if err != nil {
		t.Fatalf("产物不可访问：%v", err)
	}
	if info.Mode()&0o111 == 0 {
		t.Fatal("预期产物可执行")
	}
}

// TestProvisionNoRecipe 验证无配方工具报错。
func TestProvisionNoRecipe(t *testing.T) {
	reg := DefaultRegistry()
	provisioner := NewProvisioner(reg, t.TempDir())
	if _, err := provisioner.Provision(t.Context(), "dig"); err == nil {
		t.Fatal("预期 dig（无配方）安装报错，实际成功")
	}
}

// TestPackageBinaryName 验证产物名推导。
func TestPackageBinaryName(t *testing.T) {
	tests := []struct {
		pkg  string
		want string
	}{
		{"github.com/tomnomnom/waybackurls@latest", "waybackurls"},
		{"github.com/projectdiscovery/naabu/v2/cmd/naabu@latest", "naabu"},
		{"github.com/ctkqiang/QianKunQuan@latest", "QianKunQuan"},
	}
	for _, tc := range tests {
		if got := packageBinaryName(tc.pkg); got != tc.want {
			t.Fatalf("packageBinaryName(%q) = %q，预期 %q", tc.pkg, got, tc.want)
		}
	}
}

// TestTailOutput 验证输出截断。
func TestTailOutput(t *testing.T) {
	long := strings.Repeat("很长的输出", 100)
	got := tailOutput([]byte(long))
	if len(got) > 300 {
		t.Fatalf("预期截断到 300 字符以内，实际 %d", len(got))
	}
	_ = time.Second
}
