package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"time"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Database     DatabaseConfig     `yaml:"database"`
	Policy       PolicyConfig       `yaml:"policy"`
	Correlation  CorrelationConfig  `yaml:"correlation"`
	Server       ServerConfig       `yaml:"server"`
	Executor     ExecutorConfig     `yaml:"executor"`
	Exploitation ExploitationConfig `yaml:"exploitation"`
}

// ExecutorModeStub 为默认执行模式：仅安全桩，不发真实请求。
const ExecutorModeStub = "stub"

// ExecutorModeReal 为真实执行模式：解析能力并执行真实工具。
const ExecutorModeReal = "real"

type ExecutorConfig struct {
	Mode          string `yaml:"mode"`           // stub | real
	Timeout       string `yaml:"timeout"`        // 单步骤执行超时，如 10m
	ArtifactDir   string `yaml:"artifact_dir"`   // 产物落盘根目录
	ToolPrefix    string `yaml:"tool_prefix"`    // 临时工具前缀基目录（每运行追加 <run_id>/toolbin）
	Wordlist      string `yaml:"wordlist"`       // 目录枚举词表路径（可选）
	AutoProvision bool   `yaml:"auto_provision"` // 缺失工具自动安装（默认 false）

	TimeoutDuration time.Duration `yaml:"-"`
}

type ExploitationConfig struct {
	AutoConfirm bool `yaml:"auto_confirm"` // 利用类步骤免人工确认（默认 false，保持 fail-closed）
}

type DatabaseConfig struct {
	Driver   string         `yaml:"driver"`
	SQLite   SQLiteConfig   `yaml:"sqlite"`
	Postgres PostgresConfig `yaml:"postgres"`
}

type SQLiteConfig struct {
	Path string `yaml:"path"`
}

type PostgresConfig struct {
	DSNEnv string `yaml:"dsn_env"`
}

type PolicyConfig struct {
	MaxStepsPerRun    int `yaml:"max_steps_per_run"`
	MaxStepsPerMinute int `yaml:"max_steps_per_minute"`
}

type CorrelationConfig struct {
	Window         string        `yaml:"window"`
	WindowDuration time.Duration `yaml:"-"`
}

type ServerConfig struct {
	HTTP string `yaml:"http"`
	GRPC string `yaml:"grpc"`
}

func Default() *Config {
	return &Config{
		Database: DatabaseConfig{
			Driver:   "sqlite",
			SQLite:   SQLiteConfig{Path: "data/bas.db"},
			Postgres: PostgresConfig{DSNEnv: "BAS_POSTGRES_DSN"},
		},
		Policy: PolicyConfig{
			MaxStepsPerRun:    30,
			MaxStepsPerMinute: 5,
		},
		Correlation: CorrelationConfig{Window: "2m"},
		Server: ServerConfig{
			HTTP: "127.0.0.1:8080",
			GRPC: "127.0.0.1:9090",
		},
		Executor: ExecutorConfig{
			Mode:        ExecutorModeStub,
			Timeout:     "10m",
			ArtifactDir: "data/artifacts",
			ToolPrefix:  "data/runs",
		},
		Exploitation: ExploitationConfig{
			AutoConfirm: false,
		},
	}
}

func Load(path string) (*Config, error) {
	cfg := Default()
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取配置文件失败：%w", err)
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(cfg); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("解析配置文件失败：%w", err)
	}
	window, err := time.ParseDuration(cfg.Correlation.Window)
	if err != nil || window <= 0 {
		return nil, errors.New("correlation.window 必须为大于 0 的时长，例如 2m")
	}
	cfg.Correlation.WindowDuration = window
	execTimeout, err := time.ParseDuration(cfg.Executor.Timeout)
	if err != nil || execTimeout <= 0 {
		return nil, errors.New("executor.timeout 必须为大于 0 的时长，例如 10m")
	}
	cfg.Executor.TimeoutDuration = execTimeout
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func (c *Config) Validate() error {
	switch c.Database.Driver {
	case "sqlite":
		if c.Database.SQLite.Path == "" {
			return errors.New("database.sqlite.path 不能为空")
		}
	case "postgres":
		if c.Database.Postgres.DSNEnv == "" {
			return errors.New("database.postgres.dsn_env 不能为空")
		}
	default:
		return errors.New("database.driver 仅支持 sqlite 或 postgres")
	}
	if c.Policy.MaxStepsPerRun <= 0 || c.Policy.MaxStepsPerRun > 1000 {
		return errors.New("policy.max_steps_per_run 必须在 1 到 1000 之间")
	}
	if c.Policy.MaxStepsPerMinute <= 0 || c.Policy.MaxStepsPerMinute > 1000 {
		return errors.New("policy.max_steps_per_minute 必须在 1 到 1000 之间")
	}
	if err := ValidateLoopbackAddress("server.http", c.Server.HTTP); err != nil {
		return err
	}
	if err := ValidateLoopbackAddress("server.grpc", c.Server.GRPC); err != nil {
		return err
	}
	switch c.Executor.Mode {
	case ExecutorModeStub, ExecutorModeReal:
	default:
		return errors.New("executor.mode 仅支持 stub 或 real")
	}
	if c.Executor.ArtifactDir == "" {
		return errors.New("executor.artifact_dir 不能为空")
	}
	if c.Executor.ToolPrefix == "" {
		return errors.New("executor.tool_prefix 不能为空")
	}
	return nil
}

func ValidateLoopbackAddress(field, address string) error {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("%s 地址格式无效：%s", field, address)
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return fmt.Errorf("%s 端口无效：%s", field, port)
	}
	if host == "" {
		return fmt.Errorf("%s 仅允许监听回环地址（127.0.0.1 或 ::1）", field)
	}
	if host == "localhost" {
		return nil
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("%s 仅允许监听回环地址（127.0.0.1 或 ::1），当前为 %s", field, host)
	}
	return nil
}
