package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"strings"
	"time"

	"nezha_cyber_offsec/internal/config"
	"nezha_cyber_offsec/internal/domain"
	"nezha_cyber_offsec/internal/eventstore"
	"nezha_cyber_offsec/internal/projections"
)

type replayOutput struct {
	RunID      string                   `json:"run_id"`
	EventCount int                      `json:"event_count"`
	Timeline   projections.TimelineView `json:"timeline"`
	Findings   projections.FindingsView `json:"findings"`
	Coverage   projections.CoverageView `json:"coverage"`
}

type apiEnvelope struct {
	OK      bool            `json:"ok"`
	Code    string          `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "错误："+err.Error())
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("replay", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	configPath := fs.String("config", "config.yaml", "配置文件路径")
	compareBase := fs.String("compare", "", "可选，在线控制台地址（如 http://127.0.0.1:8080），用于比对投影结果")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("用法：replay [--config config.yaml] [--compare http://127.0.0.1:8080] <run_id>")
	}
	runID := strings.TrimSpace(fs.Arg(0))
	if runID == "" {
		return errors.New("运行 ID 不能为空")
	}
	cfg, err := config.Load(*configPath)
	if err != nil {
		return err
	}
	store, err := openStore(cfg)
	if err != nil {
		return err
	}
	defer store.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	events, err := store.Load(ctx, domain.StreamRunPrefix+runID)
	if err != nil {
		return fmt.Errorf("加载运行事件流失败：%w", err)
	}
	if len(events) == 0 {
		return fmt.Errorf("未找到运行事件流：%s%s", domain.StreamRunPrefix, runID)
	}
	if events[0].Type != domain.EventRunCreated {
		return fmt.Errorf("运行事件流首条事件不是 run.created：实际为 %s", events[0].Type)
	}
	for index, ev := range events {
		if ev.Version != int64(index+1) {
			return fmt.Errorf("运行事件流版本不连续：期望版本 %d，实际版本 %d", index+1, ev.Version)
		}
	}
	if _, err := domain.HydrateRun(events); err != nil {
		return fmt.Errorf("水合运行聚合失败：%w", err)
	}
	registry := projections.NewRegistry()
	for _, ev := range events {
		if err := registry.Apply(ev); err != nil {
			return fmt.Errorf("重放事件 %s 失败：%w", ev.ID, err)
		}
	}
	output := replayOutput{
		RunID:      runID,
		EventCount: len(events),
		Timeline:   registry.Timeline(runID),
		Findings:   registry.Findings(runID),
		Coverage:   registry.Coverage(runID),
	}
	encoded, err := json.MarshalIndent(output, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化重放结果失败：%w", err)
	}
	fmt.Println(string(encoded))
	if strings.TrimSpace(*compareBase) != "" {
		if err := compareWithOnline(*compareBase, runID, output); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "比对通过：重放结果与在线投影完全一致（timeline、findings、coverage）")
	}
	return nil
}

func openStore(cfg *config.Config) (eventstore.Store, error) {
	switch cfg.Database.Driver {
	case "sqlite":
		store, err := eventstore.OpenSQLite(cfg.Database.SQLite.Path)
		if err != nil {
			return nil, fmt.Errorf("打开事件存储失败：%w", err)
		}
		return store, nil
	case "postgres":
		dsn := strings.TrimSpace(os.Getenv(cfg.Database.Postgres.DSNEnv))
		if dsn == "" {
			return nil, fmt.Errorf("缺少环境变量 %s（PostgreSQL 连接串）", cfg.Database.Postgres.DSNEnv)
		}
		store, err := eventstore.OpenPostgres(dsn)
		if err != nil {
			return nil, fmt.Errorf("打开事件存储失败：%w", err)
		}
		return store, nil
	default:
		return nil, fmt.Errorf("不支持的数据库驱动：%s", cfg.Database.Driver)
	}
}

func compareWithOnline(baseURL, runID string, output replayOutput) error {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	client := &http.Client{Timeout: 10 * time.Second}
	expectations := []struct {
		name         string
		zhName       string
		replayedJSON json.RawMessage
	}{
		{name: "timeline", zhName: "时间线", replayedJSON: mustMarshal(output.Timeline)},
		{name: "findings", zhName: "发现", replayedJSON: mustMarshal(output.Findings)},
		{name: "coverage", zhName: "覆盖", replayedJSON: mustMarshal(output.Coverage)},
	}
	for _, item := range expectations {
		endpoint := fmt.Sprintf("%s/api/v1/projections/%s?run_id=%s", base, item.name, url.QueryEscape(runID))
		resp, err := client.Get(endpoint)
		if err != nil {
			return fmt.Errorf("请求在线投影接口失败（%s）：%w", endpoint, err)
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		resp.Body.Close()
		if readErr != nil {
			return fmt.Errorf("读取在线投影响应失败：%w", readErr)
		}
		var envelope apiEnvelope
		if err := json.Unmarshal(body, &envelope); err != nil {
			return fmt.Errorf("在线投影接口 %s 返回非 JSON 响应（HTTP %d）", item.name, resp.StatusCode)
		}
		if resp.StatusCode != http.StatusOK || !envelope.OK {
			message := envelope.Message
			if message == "" {
				message = "在线投影接口返回异常"
			}
			return fmt.Errorf("获取在线%s投影失败：%s", item.zhName, message)
		}
		equal, compareErr := jsonEqual(item.replayedJSON, envelope.Data)
		if compareErr != nil {
			return fmt.Errorf("比对%s投影失败：%w", item.zhName, compareErr)
		}
		if !equal {
			return fmt.Errorf("在线%s投影与重放结果不一致", item.zhName)
		}
	}
	return nil
}

func mustMarshal(value any) json.RawMessage {
	raw, _ := json.Marshal(value)
	return raw
}

func jsonEqual(left, right []byte) (bool, error) {
	var leftValue any
	if err := json.Unmarshal(left, &leftValue); err != nil {
		return false, err
	}
	var rightValue any
	if err := json.Unmarshal(right, &rightValue); err != nil {
		return false, err
	}
	return reflect.DeepEqual(leftValue, rightValue), nil
}
