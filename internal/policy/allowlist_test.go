package policy

import (
	"strings"
	"testing"
)

func TestNormalizeAllowlistEntryTable(t *testing.T) {
	cases := []struct {
		name        string
		raw         string
		want        string
		errContains string
	}{
		{name: "精确域名小写化", raw: " Example.COM ", want: "example.com"},
		{name: "通配子域小写化", raw: "*.Example.ORG", want: "*.example.org"},
		{name: "CIDRv4主机位归一化", raw: "10.0.0.5/24", want: "10.0.0.0/24"},
		{name: "CIDRv6保留", raw: "2001:DB8::1/32", want: "2001:db8::/32"},
		{name: "空条目", raw: "   ", errContains: "不能为空"},
		{name: "单标签域名", raw: "localhost", errContains: "至少包含两个标签"},
		{name: "通配符嵌套", raw: "*.*.example.com", errContains: "通配域名格式无效"},
		{name: "裸星号", raw: "*", errContains: "域名"},
		{name: "含协议被视作非法CIDR", raw: "https://example.com", errContains: "CIDR 网段格式无效"},
		{name: "含路径被视作非法CIDR", raw: "example.com/a", errContains: "CIDR 网段格式无效"},
		{name: "裸IP不允许", raw: "1.2.3.4", errContains: "CIDR"},
		{name: "非法CIDR掩码", raw: "10.0.0.0/33", errContains: "CIDR 网段格式无效"},
		{name: "非法CIDR地址", raw: "999.0.0.0/8", errContains: "CIDR 网段格式无效"},
		{name: "域名含下划线", raw: "bad_host.example.com", errContains: "非法字符"},
		{name: "域名以连字符开头", raw: "-bad.example.com", errContains: "连字符"},
		{name: "域名以连字符结尾", raw: "bad-.example.com", errContains: "连字符"},
		{name: "双点", raw: "a..example.com", errContains: "标签格式无效"},
		{name: "顶级标签纯数字", raw: "example.123", errContains: "纯数字"},
		{name: "超长标签", raw: strings.Repeat("a", 64) + ".com", errContains: "标签长度无效"},
		{name: "超长域名", raw: strings.Repeat("a.", 127) + "com", errContains: "超过 253"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NormalizeAllowlistEntry(tc.raw)
			if tc.errContains != "" {
				if err == nil {
					t.Fatalf("期望错误包含 %q，实际成功返回 %q", tc.errContains, got)
				}
				if !strings.Contains(err.Error(), tc.errContains) {
					t.Fatalf("错误信息应包含 %q，实际 %q", tc.errContains, err.Error())
				}
				if ValidateAllowlistEntry(tc.raw) == nil {
					t.Fatal("ValidateAllowlistEntry 应同样拒绝该条目")
				}
				return
			}
			if err != nil {
				t.Fatalf("期望成功，实际错误：%v", err)
			}
			if got != tc.want {
				t.Fatalf("归一化结果期望 %q，实际 %q", tc.want, got)
			}
			if ValidateAllowlistEntry(tc.raw) != nil {
				t.Fatal("ValidateAllowlistEntry 应接受合法条目")
			}
		})
	}
}

func TestNormalizeTargetTable(t *testing.T) {
	cases := []struct {
		name        string
		raw         string
		wantHost    string
		wantIP      bool
		errContains string
	}{
		{name: "域名小写化并去除尾点", raw: "API.Example.COM.", wantHost: "api.example.com"},
		{name: "IPv4字面量", raw: "10.1.2.3", wantHost: "10.1.2.3", wantIP: true},
		{name: "IPv6字面量", raw: "2001:db8::1", wantHost: "2001:db8::1", wantIP: true},
		{name: "IPv4映射地址", raw: "::ffff:10.1.2.3", wantHost: "10.1.2.3", wantIP: true},
		{name: "空目标", raw: "", errContains: "不能为空"},
		{name: "含协议", raw: "https://example.com", errContains: "格式无效"},
		{name: "含路径", raw: "example.com/admin", errContains: "格式无效"},
		{name: "含端口", raw: "example.com:443", errContains: "格式无效"},
		{name: "含用户信息", raw: "user@example.com", errContains: "格式无效"},
		{name: "含查询", raw: "example.com?x=1", errContains: "格式无效"},
		{name: "含空白", raw: "example.com ", errContains: "空白或控制字符"},
		{name: "含控制字符", raw: "example.com\x00", errContains: "空白或控制字符"},
		{name: "单标签", raw: "localhost", errContains: "至少包含两个标签"},
		{name: "超长", raw: strings.Repeat("a", 254), errContains: "超过限制"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NormalizeTarget(tc.raw)
			if tc.errContains != "" {
				if err == nil {
					t.Fatalf("期望错误包含 %q，实际成功返回 %+v", tc.errContains, got)
				}
				if !strings.Contains(err.Error(), tc.errContains) {
					t.Fatalf("错误信息应包含 %q，实际 %q", tc.errContains, err.Error())
				}
				return
			}
			if err != nil {
				t.Fatalf("期望成功，实际错误：%v", err)
			}
			if got.Host != tc.wantHost || got.IsIP != tc.wantIP {
				t.Fatalf("归一化结果期望 host=%q ip=%v，实际 host=%q ip=%v", tc.wantHost, tc.wantIP, got.Host, got.IsIP)
			}
		})
	}
}

func TestMatchAllowlistTable(t *testing.T) {
	allowlist := []string{"example.com", "*.example.org", "10.0.0.0/8", "2001:db8::/32", "invalid-entry", "bad/99"}
	cases := []struct {
		name        string
		allowlist   []string
		target      string
		wantMatched bool
		wantErr     string
	}{
		{name: "精确匹配", allowlist: allowlist, target: "example.com", wantMatched: true},
		{name: "精确匹配大写与尾点", allowlist: allowlist, target: "Example.Com.", wantMatched: true},
		{name: "精确匹配不覆盖子域", allowlist: allowlist, target: "www.example.com", wantMatched: false},
		{name: "通配匹配单级子域", allowlist: allowlist, target: "a.example.org", wantMatched: true},
		{name: "通配匹配多级子域", allowlist: allowlist, target: "x.y.example.org", wantMatched: true},
		{name: "通配不匹配根域", allowlist: allowlist, target: "example.org", wantMatched: false},
		{name: "通配不匹配后缀伪装", allowlist: allowlist, target: "badexample.org", wantMatched: false},
		{name: "通配不匹配前置后缀", allowlist: allowlist, target: "a.example.org.evil.com", wantMatched: false},
		{name: "CIDRv4命中", allowlist: allowlist, target: "10.200.0.9", wantMatched: true},
		{name: "CIDRv4未命中", allowlist: allowlist, target: "192.168.1.1", wantMatched: false},
		{name: "CIDRv6命中", allowlist: allowlist, target: "2001:db8:abcd::5", wantMatched: true},
		{name: "CIDRv6未命中", allowlist: allowlist, target: "2001:db9::5", wantMatched: false},
		{name: "域名不匹配CIDR", allowlist: allowlist, target: "10.0.0.1.example.com", wantMatched: false},
		{name: "IP不匹配域名条目", allowlist: allowlist, target: "93.184.216.34", wantMatched: false},
		{name: "IPv4映射地址命中v4网段", allowlist: allowlist, target: "::ffff:10.1.1.1", wantMatched: true},
		{name: "只允许通配条目的子域", allowlist: []string{"*.only.org"}, target: "deep.only.org", wantMatched: true},
		{name: "空允许列表不匹配", allowlist: []string{}, target: "example.com", wantMatched: false},
		{name: "非法目标返回错误", allowlist: allowlist, target: "http://example.com", wantErr: "格式无效"},
		{name: "允许列表含非法条目被跳过", allowlist: []string{"invalid-entry", "bad/99", "ok.example"}, target: "ok.example", wantMatched: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			matched, err := MatchAllowlist(tc.allowlist, tc.target)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("期望错误包含 %q，实际 matched=%v err=%v", tc.wantErr, matched, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("匹配不应报错：%v", err)
			}
			if matched != tc.wantMatched {
				t.Fatalf("匹配结果期望 %v，实际 %v", tc.wantMatched, matched)
			}
		})
	}
}

func TestMatchAllowlistCaseInsensitiveEntry(t *testing.T) {
	matched, err := MatchAllowlist([]string{"EXAMPLE.COM", "*.Example.ORG"}, "example.com")
	if err != nil || !matched {
		t.Fatalf("大写允许条目不匹配：matched=%v err=%v", matched, err)
	}
	matched, err = MatchAllowlist([]string{"EXAMPLE.COM", "*.Example.ORG"}, "Sub.Example.Org")
	if err != nil || !matched {
		t.Fatalf("大写通配条目或混合大小写目标不匹配：matched=%v err=%v", matched, err)
	}
}
