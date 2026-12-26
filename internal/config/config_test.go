package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeConfigFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("写入临时配置文件失败：%v", err)
	}
	return path
}

func TestLoadRepositoryConfig(t *testing.T) {
	cfg, err := Load(filepath.Join("..", "..", "config.yaml"))
	if err != nil {
		t.Fatalf("加载仓库配置失败：%v", err)
	}
	if cfg.Database.Driver != "sqlite" {
		t.Fatalf("默认数据库驱动错误：%s", cfg.Database.Driver)
	}
	if cfg.Database.SQLite.Path != "data/bas.db" {
		t.Fatalf("默认 SQLite 路径错误：%s", cfg.Database.SQLite.Path)
	}
	if cfg.Database.Postgres.DSNEnv != "BAS_POSTGRES_DSN" {
		t.Fatalf("默认 PostgreSQL 连接串环境变量错误：%s", cfg.Database.Postgres.DSNEnv)
	}
	if cfg.Policy.MaxStepsPerRun != 30 || cfg.Policy.MaxStepsPerMinute != 5 {
		t.Fatalf("默认额度配置错误：%d/%d", cfg.Policy.MaxStepsPerRun, cfg.Policy.MaxStepsPerMinute)
	}
	if cfg.Correlation.Window != "2m" || cfg.Correlation.WindowDuration != 2*time.Minute {
		t.Fatalf("默认关联窗口错误：%q/%s", cfg.Correlation.Window, cfg.Correlation.WindowDuration)
	}
	if cfg.Server.HTTP != "127.0.0.1:8080" || cfg.Server.GRPC != "127.0.0.1:9090" {
		t.Fatalf("默认监听地址错误：%s / %s", cfg.Server.HTTP, cfg.Server.GRPC)
	}
}

func TestLoadOverridesAndDefaults(t *testing.T) {
	tests := []struct {
		name    string
		content string
		check   func(t *testing.T, cfg *Config)
	}{
		{
			name:    "空文件保留默认值",
			content: "",
			check: func(t *testing.T, cfg *Config) {
				if cfg.Database.Driver != "sqlite" || cfg.Database.SQLite.Path != "data/bas.db" {
					t.Fatalf("空配置未保留数据库默认值：%+v", cfg.Database)
				}
				if cfg.Policy.MaxStepsPerRun != 30 || cfg.Policy.MaxStepsPerMinute != 5 {
					t.Fatalf("空配置未保留额度默认值：%+v", cfg.Policy)
				}
				if cfg.Correlation.WindowDuration != 2*time.Minute {
					t.Fatalf("空配置未保留关联窗口默认值：%s", cfg.Correlation.WindowDuration)
				}
				if cfg.Server.HTTP != "127.0.0.1:8080" || cfg.Server.GRPC != "127.0.0.1:9090" {
					t.Fatalf("空配置未保留监听地址默认值：%+v", cfg.Server)
				}
			},
		},
		{
			name: "完整自定义配置",
			content: `database:
  driver: sqlite
  sqlite:
    path: /tmp/custom-events.db
  postgres:
    dsn_env: CUSTOM_PG_DSN
policy:
  max_steps_per_run: 7
  max_steps_per_minute: 2
correlation:
  window: 90s
server:
  http: 127.0.0.1:18080
  grpc: "[::1]:19090"
`,
			check: func(t *testing.T, cfg *Config) {
				if cfg.Database.Driver != "sqlite" || cfg.Database.SQLite.Path != "/tmp/custom-events.db" || cfg.Database.Postgres.DSNEnv != "CUSTOM_PG_DSN" {
					t.Fatalf("数据库配置解析错误：%+v", cfg.Database)
				}
				if cfg.Policy.MaxStepsPerRun != 7 || cfg.Policy.MaxStepsPerMinute != 2 {
					t.Fatalf("额度配置解析错误：%+v", cfg.Policy)
				}
				if cfg.Correlation.Window != "90s" || cfg.Correlation.WindowDuration != 90*time.Second {
					t.Fatalf("关联窗口解析错误：%q/%s", cfg.Correlation.Window, cfg.Correlation.WindowDuration)
				}
				if cfg.Server.HTTP != "127.0.0.1:18080" || cfg.Server.GRPC != "[::1]:19090" {
					t.Fatalf("监听地址解析错误：%+v", cfg.Server)
				}
			},
		},
		{
			name: "PostgreSQL 配置继承其他默认值",
			content: `database:
  driver: postgres
  postgres:
    dsn_env: NEZHA_PG_DSN
`,
			check: func(t *testing.T, cfg *Config) {
				if cfg.Database.Driver != "postgres" || cfg.Database.Postgres.DSNEnv != "NEZHA_PG_DSN" {
					t.Fatalf("PostgreSQL 配置解析错误：%+v", cfg.Database)
				}
				if cfg.Policy.MaxStepsPerRun != 30 || cfg.Correlation.WindowDuration != 2*time.Minute {
					t.Fatalf("PostgreSQL 配置未继承默认值：%+v/%s", cfg.Policy, cfg.Correlation.WindowDuration)
				}
				if cfg.Server.HTTP != "127.0.0.1:8080" || cfg.Server.GRPC != "127.0.0.1:9090" {
					t.Fatalf("PostgreSQL 配置未继承监听地址默认值：%+v", cfg.Server)
				}
			},
		},
		{
			name: "仅覆盖额度策略",
			content: `policy:
  max_steps_per_run: 1000
  max_steps_per_minute: 1000
`,
			check: func(t *testing.T, cfg *Config) {
				if cfg.Policy.MaxStepsPerRun != 1000 || cfg.Policy.MaxStepsPerMinute != 1000 {
					t.Fatalf("额度上限值解析错误：%+v", cfg.Policy)
				}
				if cfg.Database.SQLite.Path != "data/bas.db" {
					t.Fatalf("局部配置未保留数据库默认值：%+v", cfg.Database)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := writeConfigFile(t, tt.content)
			cfg, err := Load(path)
			if err != nil {
				t.Fatalf("加载配置失败：%v", err)
			}
			tt.check(t, cfg)
		})
	}
}

func TestLoadErrorsTable(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{
			name:    "未知顶层字段",
			content: "unknown_section: 1\n",
			want:    "解析配置文件失败",
		},
		{
			name:    "未知嵌套字段",
			content: "policy:\n  bogus_field: 3\n",
			want:    "解析配置文件失败",
		},
		{
			name:    "字段类型错误",
			content: "policy:\n  max_steps_per_run: not-a-number\n",
			want:    "解析配置文件失败",
		},
		{
			name:    "YAML 语法错误",
			content: "database: [unclosed\n",
			want:    "解析配置文件失败",
		},
		{
			name:    "关联窗口为空",
			content: "correlation:\n  window: \"\"\n",
			want:    "correlation.window 必须为大于 0 的时长，例如 2m",
		},
		{
			name:    "关联窗口格式非法",
			content: "correlation:\n  window: abc\n",
			want:    "correlation.window 必须为大于 0 的时长，例如 2m",
		},
		{
			name:    "关联窗口为零",
			content: "correlation:\n  window: 0s\n",
			want:    "correlation.window 必须为大于 0 的时长，例如 2m",
		},
		{
			name:    "关联窗口为负数",
			content: "correlation:\n  window: -1m\n",
			want:    "correlation.window 必须为大于 0 的时长，例如 2m",
		},
		{
			name:    "数据库驱动不受支持",
			content: "database:\n  driver: mysql\n",
			want:    "database.driver 仅支持 sqlite 或 postgres",
		},
		{
			name:    "SQLite 路径为空",
			content: "database:\n  driver: sqlite\n  sqlite:\n    path: \"\"\n",
			want:    "database.sqlite.path 不能为空",
		},
		{
			name:    "PostgreSQL 连接串环境变量为空",
			content: "database:\n  driver: postgres\n  postgres:\n    dsn_env: \"\"\n",
			want:    "database.postgres.dsn_env 不能为空",
		},
		{
			name:    "单运行额度为零",
			content: "policy:\n  max_steps_per_run: 0\n",
			want:    "policy.max_steps_per_run 必须在 1 到 1000 之间",
		},
		{
			name:    "单运行额度为负数",
			content: "policy:\n  max_steps_per_run: -5\n",
			want:    "policy.max_steps_per_run 必须在 1 到 1000 之间",
		},
		{
			name:    "单运行额度超过上限",
			content: "policy:\n  max_steps_per_run: 1001\n",
			want:    "policy.max_steps_per_run 必须在 1 到 1000 之间",
		},
		{
			name:    "每分钟额度为零",
			content: "policy:\n  max_steps_per_minute: 0\n",
			want:    "policy.max_steps_per_minute 必须在 1 到 1000 之间",
		},
		{
			name:    "每分钟额度超过上限",
			content: "policy:\n  max_steps_per_minute: 1001\n",
			want:    "policy.max_steps_per_minute 必须在 1 到 1000 之间",
		},
		{
			name:    "HTTP 监听所有网卡",
			content: "server:\n  http: 0.0.0.0:8080\n",
			want:    "server.http 仅允许监听回环地址（127.0.0.1 或 ::1）",
		},
		{
			name:    "HTTP 监听局域网地址",
			content: "server:\n  http: 192.168.1.20:8080\n",
			want:    "server.http 仅允许监听回环地址（127.0.0.1 或 ::1）",
		},
		{
			name:    "HTTP 缺少主机",
			content: "server:\n  http: \":8080\"\n",
			want:    "server.http 仅允许监听回环地址（127.0.0.1 或 ::1）",
		},
		{
			name:    "HTTP 端口无效",
			content: "server:\n  http: 127.0.0.1:70000\n",
			want:    "server.http 端口无效：70000",
		},
		{
			name:    "HTTP 地址格式无效",
			content: "server:\n  http: 127.0.0.1\n",
			want:    "server.http 地址格式无效：127.0.0.1",
		},
		{
			name:    "gRPC 监听所有网卡",
			content: "server:\n  grpc: 0.0.0.0:9090\n",
			want:    "server.grpc 仅允许监听回环地址（127.0.0.1 或 ::1）",
		},
		{
			name:    "gRPC 端口为零",
			content: "server:\n  grpc: 127.0.0.1:0\n",
			want:    "server.grpc 端口无效：0",
		},
		{
			name:    "gRPC 端口非数字",
			content: "server:\n  grpc: 127.0.0.1:abc\n",
			want:    "server.grpc 端口无效：abc",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := writeConfigFile(t, tt.content)
			cfg, err := Load(path)
			if err == nil {
				t.Fatalf("期望配置加载失败，实际成功：%+v", cfg)
			}
			if cfg != nil {
				t.Fatalf("加载失败时不应返回配置：%+v", cfg)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("错误信息不匹配：期望包含 %q，实际 %q", tt.want, err.Error())
			}
		})
	}
}

func TestLoadMissingFile(t *testing.T) {
	cfg, err := Load(filepath.Join(t.TempDir(), "missing.yaml"))
	if err == nil {
		t.Fatalf("期望缺失配置文件时失败，实际成功：%+v", cfg)
	}
	if !strings.Contains(err.Error(), "读取配置文件失败") {
		t.Fatalf("缺失配置文件错误信息不匹配：%v", err)
	}
}

func TestDefaultValidate(t *testing.T) {
	cfg := Default()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("默认配置应通过校验：%v", err)
	}
}

func TestValidateLoopbackAddressTable(t *testing.T) {
	tests := []struct {
		name    string
		address string
		wantErr string
	}{
		{name: "IPv4 回环地址", address: "127.0.0.1:8080"},
		{name: "IPv4 回环网段其他地址", address: "127.0.0.2:65535"},
		{name: "IPv6 回环地址", address: "[::1]:9090"},
		{name: "localhost 主机名", address: "localhost:8080"},
		{name: "监听所有网卡", address: "0.0.0.0:8080", wantErr: "仅允许监听回环地址（127.0.0.1 或 ::1），当前为 0.0.0.0"},
		{name: "局域网地址", address: "192.168.1.10:8080", wantErr: "仅允许监听回环地址（127.0.0.1 或 ::1），当前为 192.168.1.10"},
		{name: "空主机", address: ":8080", wantErr: "仅允许监听回环地址（127.0.0.1 或 ::1）"},
		{name: "域名主机", address: "example.com:8080", wantErr: "仅允许监听回环地址（127.0.0.1 或 ::1），当前为 example.com"},
		{name: "端口为零", address: "127.0.0.1:0", wantErr: "端口无效：0"},
		{name: "端口超限", address: "127.0.0.1:65536", wantErr: "端口无效：65536"},
		{name: "端口为负数", address: "127.0.0.1:-1", wantErr: "端口无效：-1"},
		{name: "端口非数字", address: "127.0.0.1:abc", wantErr: "端口无效：abc"},
		{name: "缺少端口", address: "127.0.0.1", wantErr: "地址格式无效：127.0.0.1"},
		{name: "IPv6 缺少端口", address: "[::1]", wantErr: "地址格式无效：[::1]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateLoopbackAddress("server.http", tt.address)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("期望地址 %s 合法，实际报错：%v", tt.address, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("期望地址 %s 被拒绝，实际通过", tt.address)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("错误信息不匹配：期望包含 %q，实际 %q", tt.wantErr, err.Error())
			}
			if !strings.Contains(err.Error(), "server.http") {
				t.Fatalf("错误信息应包含字段名：%q", err.Error())
			}
		})
	}
}
