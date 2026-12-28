// Package toolbox 提供工具链生命周期：注册表、环境盘点、能力解析、自动安装与清理。
//
// 规划器只提出声明式「能力」（如 port_scan_tcp），本包负责把能力解析为具体工具：
// 优先使用已安装工具，其次按注册表配方自动安装最佳候选到临时前缀，任务结束后整体删除。
package toolbox

import "sort"

// 危险类别：能力按其潜在影响分级，执行层据此决定是否需要人工确认。
const (
	ClassBaseline = "baseline" // 侦察类：只读、被动或轻量主动探测
	ClassDetect   = "detect"   // 检测类：漏洞检测扫描，不利用
	ClassExploit  = "exploit"  // 利用类：凭据爆破等，默认需要人工确认
)

// 能力常量：规划器可提出的声明式动作全集。
const (
	CapHTTPBaseline     = "http_baseline"      // HTTP 基线探测
	CapDNSBaseline      = "dns_baseline"       // DNS 基线解析
	CapTLSBaseline      = "tls_baseline"       // TLS 基线检查
	CapPortScanTCP      = "port_scan_tcp"      // TCP 端口扫描
	CapServiceVersion   = "service_version"    // 服务与版本探测
	CapWebProbe         = "web_probe"          // HTTP 存活与基础指纹
	CapTechFingerprint  = "tech_fingerprint"   // Web 技术栈指纹
	CapWebCrawl         = "web_crawl"          // 页面爬行与链接收集
	CapURLGather        = "url_gather"         // 历史 URL 收集
	CapDirBrute         = "dir_brute"          // 目录/文件枚举
	CapParamDiscover    = "param_discover"     // 参数发现
	CapSubdomainEnum    = "subdomain_enum"     // 子域名枚举
	CapTLSScan          = "tls_scan"           // TLS 配置检查
	CapWAFDetect        = "waf_detect"         // WAF 识别
	CapCVEScan          = "cve_scan"           // CVE 模板扫描（nuclei）
	CapVulnScriptScan   = "vuln_script_scan"   // NSE vuln 脚本扫描
	CapNiktoScan        = "nikto_scan"         // Web 服务器已知问题扫描
	CapWPScan           = "wp_scan"            // WordPress 安全扫描
	CapSQLiDetect       = "sqli_detect"        // SQL 注入检测
	CapXSSScan          = "xss_scan"           // XSS 检测
	CapSSRFDetect       = "ssrf_detect"        // SSRF 检测
	CapIDORDetect       = "idor_detect"        // IDOR / BOLA 越权检测
	CapLFIDetect        = "lfi_detect"         // 本地文件包含检测
	CapSSTIDetect       = "ssti_detect"        // 服务端模板注入检测
	CapCORSDetect       = "cors_detect"        // CORS 配置缺陷检测
	CapRedirectDetect   = "redirect_detect"    // 开放重定向检测
	CapCRLFDetect       = "crlf_detect"        // CRLF 注入检测
	CapXXEDetect        = "xxe_detect"         // XML 外部实体检测
	CapCameraProbe      = "camera_probe"       // ONVIF/RTSP 摄像头评估（pwncamera）
	CapVectorDBAudit    = "vector_db_audit"    // 向量数据库攻击面评估（vecmap）
	CapPortCVECorrelate = "port_cve_correlate" // 端口扫描 + 服务版本 + CVE 关联（qiankunquan）
	CapCredBrute        = "cred_brute"         // 凭据爆破（利用类，需人工确认）
)

// 安装方法常量。
const (
	MethodGo            = "go"             // go install，产物落在 GOBIN（临时前缀）
	MethodPip           = "pip"            // venv + pip，产物落在临时前缀 venv/bin
	MethodBrew          = "brew"           // Homebrew，系统级安装，清理时 brew uninstall
	MethodGithubRelease = "github_release" // 下载官方 Release 资产到临时前缀
)

// Recipe 描述一种工具的安装配方。字段含义随 Method 不同：
// go：Package 为 module@version（如 github.com/tomnomnom/waybackurls@latest）；
// pip：Package 为包名（可含 ==版本）；
// brew：Package 为公式名；
// github_release：Package 为 owner/repo，AssetMatch 为资产文件名正则。
type Recipe struct {
	Method       string
	Package      string
	AssetMatch   string
	BinaryRename string // go 安装后产物名与规范名不同时改名（如 QianKunQuan → qiankunquan）
}

// ToolSpec 描述一个工具的探测、能力与安装方式。
type ToolSpec struct {
	Name         string              // 规范名
	Binaries     []string            // 可执行文件候选名
	ProbeArgs    []string            // 版本探测参数
	RequiresRoot bool                // 需要 root 才能运行（非 root 时跳过）
	ArgTemplates map[string][]string // 能力 → argv 模板；占位符 {target} {wordlist} {artifact} {h_run} {h_sig} {h_step} {h_ts}
	StdinTarget  bool                // 目标通过标准输入传入而非参数
	Recipes      []Recipe            // 安装配方，按序尝试
}

// CapabilityDef 描述一个能力：危险类别与候选工具（按优先级从高到低）。
type CapabilityDef struct {
	Name       string
	Class      string
	Candidates []string
}

// Registry 是工具与能力的静态目录。
type Registry struct {
	Tools        map[string]*ToolSpec
	Capabilities map[string]*CapabilityDef
}

// Tool 返回工具规范。
func (r *Registry) Tool(name string) (*ToolSpec, bool) {
	spec, ok := r.Tools[name]
	return spec, ok
}

// Capability 返回能力定义。
func (r *Registry) Capability(name string) (*CapabilityDef, bool) {
	def, ok := r.Capabilities[name]
	return def, ok
}

// ClassOf 返回能力的危险类别。
func (r *Registry) ClassOf(capability string) (string, bool) {
	def, ok := r.Capabilities[capability]
	if !ok {
		return "", false
	}
	return def.Class, true
}

// CapabilityNames 返回全部能力名（按字典序，保证输出确定性）。
func (r *Registry) CapabilityNames() []string {
	names := make([]string, 0, len(r.Capabilities))
	for name := range r.Capabilities {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Validate 校验注册表内部一致性：每个能力的候选工具都存在、危险类别合法、每项至少一个候选。
func (r *Registry) Validate() error {
	for name, def := range r.Capabilities {
		if len(def.Candidates) == 0 {
			return registryError(name, "能力没有候选工具")
		}
		switch def.Class {
		case ClassBaseline, ClassDetect, ClassExploit:
		default:
			return registryError(name, "危险类别无效："+def.Class)
		}
		for _, tool := range def.Candidates {
			if _, ok := r.Tools[tool]; !ok {
				return registryError(name, "候选工具未注册："+tool)
			}
		}
	}
	for name, spec := range r.Tools {
		if len(spec.Binaries) == 0 {
			return registryError(name, "工具没有可执行文件候选名")
		}
	}
	return nil
}

// DefaultRegistry 返回内置目录：覆盖常见渗透测试工具与 ctkqiang 自有工具。
// 模板中的占位符由执行器展开；{wordlist} 需要执行器提供词表路径，{artifact} 为输出落盘路径。
func DefaultRegistry() *Registry {
	tools := map[string]*ToolSpec{
		"rustscan": {
			Name: "rustscan", Binaries: []string{"rustscan"}, ProbeArgs: []string{"--version"},
			ArgTemplates: map[string][]string{
				CapPortScanTCP: {"-a", "{target}", "--ulimit", "5000", "-b", "1500", "-t", "2000", "--accessible"},
			},
			Recipes: []Recipe{{Method: MethodBrew, Package: "rustscan"}},
		},
		"nmap": {
			Name: "nmap", Binaries: []string{"nmap"}, ProbeArgs: []string{"--version"}, RequiresRoot: true,
			ArgTemplates: map[string][]string{
				CapPortScanTCP:    {"-sS", "-p", "1-1000", "--open", "-T4", "{target}"},
				CapServiceVersion: {"-sV", "-T4", "{target}"},
				CapVulnScriptScan: {"-sV", "--script", "vuln", "{target}"},
				CapTLSScan:        {"-sV", "--script", "ssl-enum-ciphers", "-p", "443", "{target}"},
				CapTLSBaseline:    {"-sV", "-p", "443", "{target}"},
			},
			Recipes: []Recipe{{Method: MethodBrew, Package: "nmap"}},
		},
		"naabu": {
			Name: "naabu", Binaries: []string{"naabu"}, ProbeArgs: []string{"-version"},
			ArgTemplates: map[string][]string{
				CapPortScanTCP: {"-host", "{target}", "-silent", "-top-ports", "1000"},
			},
			Recipes: []Recipe{{Method: MethodGo, Package: "github.com/projectdiscovery/naabu/v2/cmd/naabu@latest"}},
		},
		"httpx": {
			Name: "httpx", Binaries: []string{"httpx"}, ProbeArgs: []string{"-version"},
			ArgTemplates: map[string][]string{
				CapWebProbe:        {"-u", "{target}", "-silent", "-status-code", "-title", "-tech-detect", "-follow-redirects", "-H", "X-Pentest-Run-ID: {h_run}", "-H", "X-Pentest-Signature: {h_sig}", "-H", "X-Pentest-Step-ID: {h_step}", "-H", "X-Pentest-Timestamp: {h_ts}"},
				CapTechFingerprint: {"-u", "{target}", "-silent", "-tech-detect"},
			},
			Recipes: []Recipe{{Method: MethodGo, Package: "github.com/projectdiscovery/httpx/cmd/httpx@latest"}},
		},
		"whatweb": {
			Name: "whatweb", Binaries: []string{"whatweb"}, ProbeArgs: []string{"--version"},
			ArgTemplates: map[string][]string{
				CapWebProbe:        {"-a", "1", "--no-errors", "{target}"},
				CapTechFingerprint: {"-a", "3", "--no-errors", "{target}"},
			},
			Recipes: []Recipe{{Method: MethodBrew, Package: "whatweb"}},
		},
		"wafw00f": {
			Name: "wafw00f", Binaries: []string{"wafw00f"}, ProbeArgs: []string{"-v"},
			ArgTemplates: map[string][]string{
				CapWAFDetect: {"-a", "-q", "{target}"},
			},
			Recipes: []Recipe{{Method: MethodPip, Package: "wafw00f"}},
		},
		"nuclei": {
			Name: "nuclei", Binaries: []string{"nuclei"}, ProbeArgs: []string{"-version"},
			ArgTemplates: map[string][]string{
				CapCVEScan:        {"-u", "{target}", "-severity", "low,medium,high,critical", "-silent", "-no-color"},
				CapSSRFDetect:     {"-u", "{target}", "-tags", "ssrf", "-silent", "-no-color"},
				CapIDORDetect:     {"-u", "{target}", "-tags", "idor", "-silent", "-no-color"},
				CapLFIDetect:      {"-u", "{target}", "-tags", "lfi", "-silent", "-no-color"},
				CapSSTIDetect:     {"-u", "{target}", "-tags", "ssti", "-silent", "-no-color"},
				CapCORSDetect:     {"-u", "{target}", "-tags", "cors", "-silent", "-no-color"},
				CapRedirectDetect: {"-u", "{target}", "-tags", "redirect", "-silent", "-no-color"},
				CapCRLFDetect:     {"-u", "{target}", "-tags", "crlf", "-silent", "-no-color"},
				CapXXEDetect:      {"-u", "{target}", "-tags", "xxe", "-silent", "-no-color"},
			},
			Recipes: []Recipe{{Method: MethodGo, Package: "github.com/projectdiscovery/nuclei/v3/cmd/nuclei@latest"}},
		},
		"nikto": {
			Name: "nikto", Binaries: []string{"nikto"}, ProbeArgs: []string{"-Version"},
			ArgTemplates: map[string][]string{
				CapNiktoScan: {"-h", "{target}", "-nointeractive", "-Tuning", "1234567"},
			},
			Recipes: []Recipe{{Method: MethodBrew, Package: "nikto"}},
		},
		"wpscan": {
			Name: "wpscan", Binaries: []string{"wpscan"}, ProbeArgs: []string{"--version"},
			ArgTemplates: map[string][]string{
				CapWPScan: {"--url", "{target}", "--no-banner", "--random-user-agent", "--disable-tls-checks"},
			},
			Recipes: []Recipe{{Method: MethodBrew, Package: "wpscan"}},
		},
		"ffuf": {
			Name: "ffuf", Binaries: []string{"ffuf"}, ProbeArgs: []string{"-V"},
			ArgTemplates: map[string][]string{
				CapDirBrute: {"-u", "{target}/FUZZ", "-w", "{wordlist}", "-mc", "200,204,301,302,307,401,403", "-t", "50", "-s"},
			},
			Recipes: []Recipe{{Method: MethodGo, Package: "github.com/ffuf/ffuf/v2@latest"}},
		},
		"gobuster": {
			Name: "gobuster", Binaries: []string{"gobuster"}, ProbeArgs: []string{"version"},
			ArgTemplates: map[string][]string{
				CapDirBrute: {"dir", "-u", "{target}", "-w", "{wordlist}", "-q", "-t", "50"},
			},
			Recipes: []Recipe{{Method: MethodGo, Package: "github.com/OJ/gobuster/v3@latest"}},
		},
		"dirb": {
			Name: "dirb", Binaries: []string{"dirb"}, ProbeArgs: []string{"-h"},
			ArgTemplates: map[string][]string{
				CapDirBrute: {"{target}", "{wordlist}", "-S", "-r"},
			},
			Recipes: []Recipe{{Method: MethodBrew, Package: "dirb"}},
		},
		"sqlmap": {
			Name: "sqlmap", Binaries: []string{"sqlmap"}, ProbeArgs: []string{"--version"},
			ArgTemplates: map[string][]string{
				CapSQLiDetect: {"-u", "{target}", "--batch", "--smart", "--level=1", "--risk=1", "--flush-session"},
			},
			Recipes: []Recipe{{Method: MethodPip, Package: "sqlmap"}},
		},
		"dalfox": {
			Name: "dalfox", Binaries: []string{"dalfox"}, ProbeArgs: []string{"version"},
			ArgTemplates: map[string][]string{
				CapXSSScan: {"url", "{target}", "--silent", "--no-color", "--no-spinner"},
			},
			Recipes: []Recipe{{Method: MethodGo, Package: "github.com/hahwul/dalfox/v2@latest"}},
		},
		"kxss": {
			Name: "kxss", Binaries: []string{"kxss"}, ProbeArgs: []string{"-h"}, StdinTarget: true,
			ArgTemplates: map[string][]string{
				CapXSSScan: {},
			},
			Recipes: []Recipe{{Method: MethodGo, Package: "github.com/Emoe/kxss@latest"}},
		},
		"katana": {
			Name: "katana", Binaries: []string{"katana"}, ProbeArgs: []string{"-version"},
			ArgTemplates: map[string][]string{
				CapWebCrawl: {"-u", "{target}", "-silent", "-d", "3"},
			},
			Recipes: []Recipe{{Method: MethodGo, Package: "github.com/projectdiscovery/katana/cmd/katana@latest"}},
		},
		"gau": {
			Name: "gau", Binaries: []string{"gau"}, ProbeArgs: []string{"--version"},
			ArgTemplates: map[string][]string{
				CapURLGather: {"{target}"},
			},
			Recipes: []Recipe{{Method: MethodGo, Package: "github.com/lc/gau/v2/cmd/gau@latest"}},
		},
		"waybackurls": {
			Name: "waybackurls", Binaries: []string{"waybackurls"}, ProbeArgs: []string{"-h"},
			ArgTemplates: map[string][]string{
				CapURLGather: {"{target}"},
			},
			Recipes: []Recipe{{Method: MethodGo, Package: "github.com/tomnomnom/waybackurls@latest"}},
		},
		"arjun": {
			Name: "arjun", Binaries: []string{"arjun"}, ProbeArgs: []string{"--version"},
			ArgTemplates: map[string][]string{
				CapParamDiscover: {"-u", "{target}"},
			},
			Recipes: []Recipe{{Method: MethodPip, Package: "arjun"}},
		},
		"subfinder": {
			Name: "subfinder", Binaries: []string{"subfinder"}, ProbeArgs: []string{"-version"},
			ArgTemplates: map[string][]string{
				CapSubdomainEnum: {"-d", "{target}", "-silent"},
			},
			Recipes: []Recipe{{Method: MethodGo, Package: "github.com/projectdiscovery/subfinder/v2/cmd/subfinder@latest"}},
		},
		"amass": {
			Name: "amass", Binaries: []string{"amass"}, ProbeArgs: []string{"-version"},
			ArgTemplates: map[string][]string{
				CapSubdomainEnum: {"enum", "-passive", "-d", "{target}"},
			},
			Recipes: []Recipe{{Method: MethodBrew, Package: "amass"}},
		},
		"dnsx": {
			Name: "dnsx", Binaries: []string{"dnsx"}, ProbeArgs: []string{"-version"},
			ArgTemplates: map[string][]string{
				CapSubdomainEnum: {"-d", "{target}", "-silent", "-a", "-resp"},
			},
			Recipes: []Recipe{{Method: MethodGo, Package: "github.com/projectdiscovery/dnsx/cmd/dnsx@latest"}},
		},
		"tlsx": {
			Name: "tlsx", Binaries: []string{"tlsx"}, ProbeArgs: []string{"-version"},
			ArgTemplates: map[string][]string{
				CapTLSScan:     {"-u", "{target}", "-silent"},
				CapTLSBaseline: {"-u", "{target}", "-silent"},
			},
			Recipes: []Recipe{{Method: MethodGo, Package: "github.com/projectdiscovery/tlsx/cmd/tlsx@latest"}},
		},
		"dig": {
			Name: "dig", Binaries: []string{"dig"}, ProbeArgs: []string{"-v"},
			ArgTemplates: map[string][]string{
				CapDNSBaseline: {"+short", "{target}", "A", "AAAA"},
			},
		},
		"curl": {
			Name: "curl", Binaries: []string{"curl"}, ProbeArgs: []string{"--version"},
			ArgTemplates: map[string][]string{
				CapHTTPBaseline: {"-sS", "-I", "-m", "10", "-H", "X-Pentest-Run-ID: {h_run}", "-H", "X-Pentest-Signature: {h_sig}", "-H", "X-Pentest-Step-ID: {h_step}", "-H", "X-Pentest-Timestamp: {h_ts}", "{target}"},
			},
		},
		"hydra": {
			Name: "hydra", Binaries: []string{"hydra"}, ProbeArgs: []string{"-h"},
			ArgTemplates: map[string][]string{
				CapCredBrute: {"-L", "{userlist}", "-P", "{wordlist}", "{target}", "{service}"},
			},
			Recipes: []Recipe{{Method: MethodBrew, Package: "hydra"}},
		},
		"qiankunquan": {
			Name: "qiankunquan", Binaries: []string{"qiankunquan", "QianKunQuan"}, ProbeArgs: []string{"--version"},
			ArgTemplates: map[string][]string{
				CapPortCVECorrelate: {"full", "-t", "{target}"},
				CapPortScanTCP:      {"scan", "-t", "{target}", "-p", "common"},
				CapSubdomainEnum:    {"subdomain", "-d", "{target}"},
			},
			Recipes: []Recipe{{Method: MethodGo, Package: "github.com/ctkqiang/QianKunQuan@latest", BinaryRename: "qiankunquan"}},
		},
		"vecmap": {
			Name: "vecmap", Binaries: []string{"vecmap"}, ProbeArgs: []string{"version"},
			ArgTemplates: map[string][]string{
				CapVectorDBAudit: {"scan", "--authorize", "{target}"},
			},
			Recipes: []Recipe{{Method: MethodGo, Package: "github.com/ctkqiang/vecmap/cmd/vecmap@latest"}},
		},
		"pwncamera": {
			Name: "pwncamera", Binaries: []string{"pwncamera"}, ProbeArgs: []string{"version"},
			ArgTemplates: map[string][]string{
				CapCameraProbe: {"scan", "{target}"},
			},
			Recipes: []Recipe{{Method: MethodGo, Package: "github.com/ctkqiang/PwnCamera/cmd/pwncamera@latest"}},
		},
	}
	capabilities := map[string]*CapabilityDef{
		CapHTTPBaseline:     {Name: CapHTTPBaseline, Class: ClassBaseline, Candidates: []string{"curl"}},
		CapDNSBaseline:      {Name: CapDNSBaseline, Class: ClassBaseline, Candidates: []string{"dig"}},
		CapTLSBaseline:      {Name: CapTLSBaseline, Class: ClassBaseline, Candidates: []string{"tlsx", "nmap"}},
		CapPortScanTCP:      {Name: CapPortScanTCP, Class: ClassBaseline, Candidates: []string{"rustscan", "nmap", "naabu", "qiankunquan"}},
		CapServiceVersion:   {Name: CapServiceVersion, Class: ClassBaseline, Candidates: []string{"nmap"}},
		CapWebProbe:         {Name: CapWebProbe, Class: ClassBaseline, Candidates: []string{"httpx", "whatweb"}},
		CapTechFingerprint:  {Name: CapTechFingerprint, Class: ClassBaseline, Candidates: []string{"whatweb", "httpx"}},
		CapWebCrawl:         {Name: CapWebCrawl, Class: ClassBaseline, Candidates: []string{"katana"}},
		CapURLGather:        {Name: CapURLGather, Class: ClassBaseline, Candidates: []string{"gau", "waybackurls"}},
		CapDirBrute:         {Name: CapDirBrute, Class: ClassBaseline, Candidates: []string{"ffuf", "gobuster", "dirb"}},
		CapParamDiscover:    {Name: CapParamDiscover, Class: ClassBaseline, Candidates: []string{"arjun"}},
		CapSubdomainEnum:    {Name: CapSubdomainEnum, Class: ClassBaseline, Candidates: []string{"subfinder", "amass", "dnsx", "qiankunquan"}},
		CapTLSScan:          {Name: CapTLSScan, Class: ClassBaseline, Candidates: []string{"tlsx", "nmap"}},
		CapWAFDetect:        {Name: CapWAFDetect, Class: ClassBaseline, Candidates: []string{"wafw00f"}},
		CapCVEScan:          {Name: CapCVEScan, Class: ClassDetect, Candidates: []string{"nuclei"}},
		CapSSRFDetect:       {Name: CapSSRFDetect, Class: ClassDetect, Candidates: []string{"nuclei"}},
		CapIDORDetect:       {Name: CapIDORDetect, Class: ClassDetect, Candidates: []string{"nuclei"}},
		CapLFIDetect:        {Name: CapLFIDetect, Class: ClassDetect, Candidates: []string{"nuclei"}},
		CapSSTIDetect:       {Name: CapSSTIDetect, Class: ClassDetect, Candidates: []string{"nuclei"}},
		CapCORSDetect:       {Name: CapCORSDetect, Class: ClassDetect, Candidates: []string{"nuclei"}},
		CapRedirectDetect:   {Name: CapRedirectDetect, Class: ClassDetect, Candidates: []string{"nuclei"}},
		CapCRLFDetect:       {Name: CapCRLFDetect, Class: ClassDetect, Candidates: []string{"nuclei"}},
		CapXXEDetect:        {Name: CapXXEDetect, Class: ClassDetect, Candidates: []string{"nuclei"}},
		CapVulnScriptScan:   {Name: CapVulnScriptScan, Class: ClassDetect, Candidates: []string{"nmap"}},
		CapNiktoScan:        {Name: CapNiktoScan, Class: ClassDetect, Candidates: []string{"nikto"}},
		CapWPScan:           {Name: CapWPScan, Class: ClassDetect, Candidates: []string{"wpscan"}},
		CapSQLiDetect:       {Name: CapSQLiDetect, Class: ClassDetect, Candidates: []string{"sqlmap"}},
		CapXSSScan:          {Name: CapXSSScan, Class: ClassDetect, Candidates: []string{"dalfox", "kxss"}},
		CapCameraProbe:      {Name: CapCameraProbe, Class: ClassDetect, Candidates: []string{"pwncamera"}},
		CapVectorDBAudit:    {Name: CapVectorDBAudit, Class: ClassDetect, Candidates: []string{"vecmap"}},
		CapPortCVECorrelate: {Name: CapPortCVECorrelate, Class: ClassDetect, Candidates: []string{"qiankunquan"}},
		CapCredBrute:        {Name: CapCredBrute, Class: ClassExploit, Candidates: []string{"hydra"}},
	}
	return &Registry{Tools: tools, Capabilities: capabilities}
}
