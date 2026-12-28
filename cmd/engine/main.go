package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"nezha_cyber_offsec/internal/agents/planner"
	"nezha_cyber_offsec/internal/app"
	"nezha_cyber_offsec/internal/bus"
	"nezha_cyber_offsec/internal/config"
	"nezha_cyber_offsec/internal/eventstore"
	"nezha_cyber_offsec/internal/grpcapi"
	pb "nezha_cyber_offsec/internal/grpcapi/pb"
	"nezha_cyber_offsec/internal/httpapi"
	"nezha_cyber_offsec/internal/llm"
	"nezha_cyber_offsec/internal/projections"
	"nezha_cyber_offsec/internal/runners"
	"nezha_cyber_offsec/internal/toolbox"
)

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo})))
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(2)
	}
	command := os.Args[1]
	args := os.Args[2:]
	var err error
	switch command {
	case "serve":
		err = runServe(args)
	case "status":
		err = cmdStatus(args)
	case "runs":
		err = cmdRuns(args)
	case "run":
		err = cmdRun(args)
	case "steps":
		err = cmdSteps(args)
	case "create-run":
		err = cmdCreateRun(args)
	case "restart":
		err = cmdRestart(args)
	case "approve":
		err = cmdApprove(args)
	case "plan":
		err = cmdPlan(args)
	case "telemetry":
		err = cmdTelemetry(args)
	case "kill-switch":
		err = cmdKillSwitch(args)
	case "stream":
		err = cmdStream(args)
	case "projections":
		err = cmdProjections(args)
	case "help", "-h", "--help":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "未知子命令：%s\n\n", command)
		printUsage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "错误："+err.Error())
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Print(`哪吒网络安全红队指挥控制台

用法：
  engine serve [--config config.yaml]
  engine status [--grpc 地址]
  engine runs [--grpc 地址]
  engine run <运行 ID> [--grpc 地址]
  engine steps <运行 ID> [--grpc 地址]
  engine create-run --engagement <编号> --targets <目标列表> --window-start <RFC3339> --window-end <RFC3339> [--ownership-verified] [--max-steps N] [--max-per-minute N]
  engine restart --run <运行 ID> [--window-start <RFC3339>] [--window-end <RFC3339>]
  engine approve <运行 ID> <步骤 ID>
  engine plan <运行 ID>
  engine telemetry --run <运行 ID> --alert <警报 ID> [--step <步骤 ID>] --observed-at <RFC3339 或 now> --source <来源> --rule <规则> [--message <描述>]
  engine kill-switch [--run <运行 ID>] --confirm
  engine stream [--run <运行 ID>]
  engine projections <timeline|findings|coverage> [--run <运行 ID>]

说明：
  serve        加载配置与密钥并启动 gRPC 核心服务和控制台，缺少必需环境变量时拒绝启动。
  status       查看 Kill switch 状态与活跃运行数。
  runs         列出全部授权运行。
  run          查看单个授权运行摘要。
  steps        查看运行下的步骤、闸门判定与关联结果。
  create-run   创建授权运行，--targets 使用逗号分隔的域名、*.子域通配符或 CIDR。
  restart      按原授权范围重新运行已停止的运行，可用 --window-start/--window-end 覆盖原时间窗。
  approve      对指定步骤触发策略闸门审批。
  plan         立即触发规划子代理生成提案。
  telemetry    导入外部遥测警报。
  kill-switch  终止全部活跃运行（全局）或指定运行，必须显式传入 --confirm。
  stream       订阅实时领域事件流，按 Ctrl+C 退出。
  projections  输出时间线、发现或覆盖投影。

环境变量：
  DEEPSEEK_API_KEY   DeepSeek API 密钥（serve 必需，仅通过请求头发送）
  DEEPSEEK_MODEL     DeepSeek 模型名（serve 必需）
  DEEPSEEK_TIMEOUT   模型调用超时，默认 30s
  DEEPSEEK_BASE_URL  可选，模型服务地址，默认 https://api.deepseek.com
  BAS_HMAC_SECRET    执行器请求签名密钥（serve 必需）
  BAS_POSTGRES_DSN   PostgreSQL 连接串（database.driver 为 postgres 时必需）
`)
}

func runServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	configPath := fs.String("config", "config.yaml", "配置文件路径")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	cfg, err := config.Load(*configPath)
	if err != nil {
		return err
	}
	llmCfg, err := llm.ConfigFromEnv(os.Getenv)
	if err != nil {
		return fmt.Errorf("启动被拒绝：%w", err)
	}
	hmacSecret := strings.TrimSpace(os.Getenv("BAS_HMAC_SECRET"))
	if hmacSecret == "" {
		return errors.New("启动被拒绝：缺少必需环境变量 BAS_HMAC_SECRET")
	}
	llmClient, err := llm.NewDeepSeekClient(llmCfg)
	if err != nil {
		return fmt.Errorf("启动被拒绝：%w", err)
	}
	store, err := openStore(cfg)
	if err != nil {
		return err
	}
	defer store.Close()

	eventBus := bus.New()
	defer eventBus.Close()
	projectionRegistry := projections.NewRegistry()
	var inventory *toolbox.Inventory
	if cfg.Executor.Mode == config.ExecutorModeReal {
		discoverer := toolbox.NewDiscoverer(toolbox.DefaultRegistry(), time.Now, 5*time.Second)
		discoverer.ExtraDirs = toolbox.DefaultExtraDirs()
		inventory, err = discoverer.Scan(context.Background())
		if err != nil {
			return fmt.Errorf("启动被拒绝：工具环境盘点失败：%w", err)
		}
		foundCount := len(inventory.ListTools())
		missing := inventory.MissingTools(toolbox.DefaultRegistry())
		fmt.Printf("真实执行模式：工具盘点完成（已定位 %d 个工具，缺失 %d 个）\n", foundCount, len(missing))
		if len(missing) > 0 {
			fmt.Printf("缺失工具：%s\n", strings.Join(missing, "、"))
			if cfg.Executor.AutoProvision {
				fmt.Println("缺失工具将在步骤执行时按需自动安装到运行级临时前缀，运行结束后删除")
			}
		}
	}
	var allowedActions []string
	if cfg.Executor.Mode == config.ExecutorModeReal {
		allowedActions = toolbox.DefaultRegistry().CapabilityNames()
	}
	service := app.NewService(app.ServiceOptions{
		Store:                    store,
		Bus:                      eventBus,
		Now:                      time.Now,
		DefaultMaxSteps:          cfg.Policy.MaxStepsPerRun,
		DefaultMaxStepsPerMinute: cfg.Policy.MaxStepsPerMinute,
		AllowedActions:           allowedActions,
	})
	engine := app.NewEngine(app.EngineOptions{
		Service:           service,
		Bus:               eventBus,
		Projections:       projectionRegistry,
		Planner:           planner.New(llmClient),
		Executor:          runners.NewStubExecutor([]byte(hmacSecret), time.Now),
		CorrelationWindow: cfg.Correlation.WindowDuration,
		Now:               time.Now,
		Logger:            slog.Default(),

		Mode:               cfg.Executor.Mode,
		Secret:             []byte(hmacSecret),
		Inventory:          inventory,
		ArtifactDir:        cfg.Executor.ArtifactDir,
		Wordlist:           cfg.Executor.Wordlist,
		ToolPrefixBase:     cfg.Executor.ToolPrefix,
		AutoProvision:      cfg.Executor.AutoProvision,
		AutoConfirmExploit: cfg.Exploitation.AutoConfirm,
		ExecutionTimeout:   cfg.Executor.TimeoutDuration,
	})
	if err := engine.Start(context.Background()); err != nil {
		return fmt.Errorf("启动核心引擎失败：%w", err)
	}

	grpcListener, err := net.Listen("tcp", cfg.Server.GRPC)
	if err != nil {
		shutdownEngine(engine)
		return fmt.Errorf("监听 gRPC 地址 %s 失败：%w", cfg.Server.GRPC, err)
	}
	grpcServer := grpc.NewServer()
	grpcapi.Register(grpcServer, grpcapi.NewServer(engine))
	grpcErrCh := make(chan error, 1)
	go func() {
		grpcErrCh <- grpcServer.Serve(grpcListener)
	}()

	conn, err := grpc.NewClient(grpcListener.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		grpcServer.Stop()
		shutdownEngine(engine)
		return fmt.Errorf("创建内部 gRPC 客户端失败：%w", err)
	}
	defer conn.Close()
	router, err := httpapi.NewRouter(pb.NewEngineClient(conn))
	if err != nil {
		grpcServer.Stop()
		shutdownEngine(engine)
		return err
	}
	httpListener, err := net.Listen("tcp", cfg.Server.HTTP)
	if err != nil {
		grpcServer.Stop()
		shutdownEngine(engine)
		return fmt.Errorf("监听控制台地址 %s 失败：%w", cfg.Server.HTTP, err)
	}
	httpBaseCtx, httpBaseCancel := context.WithCancel(context.Background())
	defer httpBaseCancel()
	httpServer := &http.Server{
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext: func(net.Listener) context.Context {
			return httpBaseCtx
		},
	}
	httpErrCh := make(chan error, 1)
	go func() {
		serveErr := httpServer.Serve(httpListener)
		if errors.Is(serveErr, http.ErrServerClosed) {
			serveErr = nil
		}
		httpErrCh <- serveErr
	}()

	fmt.Println("哪吒网络安全红队指挥控制台已上线")
	fmt.Printf("控制台地址：http://%s\n", httpListener.Addr().String())
	fmt.Printf("gRPC 核心服务：%s\n", grpcListener.Addr().String())
	fmt.Println("按 Ctrl+C 安全退出")

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	var runErr error
	select {
	case sig := <-sigCh:
		fmt.Printf("\n收到退出信号 %s，正在执行安全停机…\n", sig)
	case runErr = <-httpErrCh:
		if runErr != nil {
			fmt.Fprintln(os.Stderr, "控制台 HTTP 服务异常退出："+runErr.Error())
		}
	case runErr = <-grpcErrCh:
		if runErr != nil {
			fmt.Fprintln(os.Stderr, "gRPC 核心服务异常退出："+runErr.Error())
		}
	}

	httpBaseCancel()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		slog.Warn("控制台 HTTP 服务停机超时", "error", err)
	}
	if err := engine.Shutdown(shutdownCtx); err != nil {
		slog.Warn("核心引擎停机超时", "error", err)
	}
	grpcDone := make(chan struct{})
	go func() {
		grpcServer.GracefulStop()
		close(grpcDone)
	}()
	select {
	case <-grpcDone:
	case <-shutdownCtx.Done():
		grpcServer.Stop()
	}
	fmt.Println("哪吒网络安全红队指挥控制台已安全退出")
	return runErr
}

func openStore(cfg *config.Config) (eventstore.Store, error) {
	switch cfg.Database.Driver {
	case "sqlite":
		store, err := eventstore.OpenSQLite(cfg.Database.SQLite.Path)
		if err != nil {
			return nil, fmt.Errorf("打开事件存储失败：%w", err)
		}
		slog.Info("事件存储已就绪", "驱动", "sqlite", "路径", cfg.Database.SQLite.Path)
		return store, nil
	case "postgres":
		dsn := strings.TrimSpace(os.Getenv(cfg.Database.Postgres.DSNEnv))
		if dsn == "" {
			return nil, fmt.Errorf("启动被拒绝：缺少环境变量 %s（PostgreSQL 连接串）", cfg.Database.Postgres.DSNEnv)
		}
		store, err := eventstore.OpenPostgres(dsn)
		if err != nil {
			return nil, fmt.Errorf("打开事件存储失败：%w", err)
		}
		slog.Info("事件存储已就绪", "驱动", "postgres")
		return store, nil
	default:
		return nil, fmt.Errorf("不支持的数据库驱动：%s", cfg.Database.Driver)
	}
}

func shutdownEngine(engine *app.Engine) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = engine.Shutdown(ctx)
}

func defaultGRPCAddr() string {
	if addr := strings.TrimSpace(os.Getenv("BAS_GRPC_ADDR")); addr != "" {
		return addr
	}
	return "127.0.0.1:9090"
}

func connect(addr string) (pb.EngineClient, *grpc.ClientConn, error) {
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, nil, fmt.Errorf("创建 gRPC 客户端失败：%w", err)
	}
	return pb.NewEngineClient(conn), conn, nil
}

func containsChinese(text string) bool {
	for _, r := range text {
		if r >= 0x4E00 && r <= 0x9FFF {
			return true
		}
	}
	return false
}

func describeRPCError(err error) error {
	st, ok := status.FromError(err)
	if !ok {
		return err
	}
	if st.Code() == codes.Unavailable {
		return errors.New("无法连接核心引擎服务，请确认已运行 engine serve 并检查 gRPC 地址")
	}
	if message := st.Message(); message != "" && containsChinese(message) {
		return errors.New(message)
	}
	switch st.Code() {
	case codes.NotFound:
		return errors.New("请求的资源不存在")
	case codes.InvalidArgument:
		return errors.New("请求参数无效")
	case codes.FailedPrecondition:
		return errors.New("当前状态不允许执行该操作")
	case codes.DeadlineExceeded:
		return errors.New("核心引擎请求超时")
	default:
		return errors.New("核心引擎返回未知错误")
	}
}

func printProto(message proto.Message) {
	raw, err := protojson.MarshalOptions{Multiline: true, Indent: "  ", UseProtoNames: true}.Marshal(message)
	if err != nil {
		fmt.Fprintln(os.Stderr, "序列化输出失败："+err.Error())
		return
	}
	fmt.Println(string(raw))
}

func displayTime(value string) string {
	if value == "" {
		return "—"
	}
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return value
	}
	return parsed.UTC().Format("2006-01-02 15:04:05 UTC")
}

func yesNo(value bool, yesText, noText string) string {
	if value {
		return yesText
	}
	return noText
}

func runStatusText(statusText, stopReason string) string {
	if statusText != "stopped" {
		return "进行中"
	}
	switch stopReason {
	case "kill_switch":
		return "已终止（Kill switch）"
	case "budget_exhausted":
		return "已终止（额度耗尽）"
	case "shutdown":
		return "已停止（服务停机）"
	case "manual":
		return "已停止（人工停止）"
	default:
		return "已停止"
	}
}

func stepStatusText(step *pb.Step) string {
	switch step.GetStatus() {
	case "proposed":
		return "待审批"
	case "approved":
		return "已批准"
	case "rejected":
		return "已拒绝"
	case "completed":
		return "已完成"
	default:
		return step.GetStatus()
	}
}

func classificationText(value string) string {
	switch value {
	case "detected":
		return "detected（已检出）"
	case "missed":
		return "missed（漏检）"
	case "noisy":
		return "noisy（告警噪声）"
	case "":
		return "尚未关联"
	default:
		return value
	}
}

func parseArgs(fs *flag.FlagSet, args []string) error {
	flags := make([]string, 0, len(args))
	positionals := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positionals = append(positionals, args[i+1:]...)
			break
		}
		if len(arg) > 1 && strings.HasPrefix(arg, "-") {
			flags = append(flags, arg)
			name := strings.TrimLeft(arg, "-")
			if strings.Contains(name, "=") {
				continue
			}
			defined := fs.Lookup(name)
			if defined == nil {
				continue
			}
			if boolFlag, ok := defined.Value.(interface{ IsBoolFlag() bool }); ok && boolFlag.IsBoolFlag() {
				continue
			}
			if i+1 >= len(args) {
				return fmt.Errorf("参数 %s 缺少取值", arg)
			}
			i++
			flags = append(flags, args[i])
			continue
		}
		positionals = append(positionals, arg)
	}
	return fs.Parse(append(flags, positionals...))
}

func cmdStatus(args []string) error {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	grpcAddr := fs.String("grpc", defaultGRPCAddr(), "核心引擎 gRPC 地址")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	client, conn, err := connect(*grpcAddr)
	if err != nil {
		return err
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	resp, err := client.GetStatus(ctx, &pb.GetStatusRequest{})
	if err != nil {
		return describeRPCError(err)
	}
	fmt.Printf("服务状态：%s\n", resp.GetStatusZh())
	fmt.Printf("Kill switch：%s\n", yesNo(resp.GetKillSwitchActive(), "已触发", "未触发"))
	fmt.Printf("活跃运行数：%d\n", resp.GetActiveRuns())
	fmt.Printf("引擎版本：%s\n", resp.GetVersion())
	return nil
}

func cmdRuns(args []string) error {
	fs := flag.NewFlagSet("runs", flag.ContinueOnError)
	grpcAddr := fs.String("grpc", defaultGRPCAddr(), "核心引擎 gRPC 地址")
	jsonOutput := fs.Bool("json", false, "以 JSON 输出")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	client, conn, err := connect(*grpcAddr)
	if err != nil {
		return err
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	resp, err := client.ListRuns(ctx, &pb.ListRunsRequest{})
	if err != nil {
		return describeRPCError(err)
	}
	if *jsonOutput {
		printProto(resp)
		return nil
	}
	if len(resp.GetRuns()) == 0 {
		fmt.Println("暂无授权运行")
		return nil
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "运行 ID\t授权编号\t状态\t已批准/上限\t已拒绝\t已完成\t检出/漏检/噪声\t创建时间")
	for _, run := range resp.GetRuns() {
		fmt.Fprintf(w, "%s\t%s\t%s\t%d/%d\t%d\t%d\t%d/%d/%d\t%s\n",
			run.GetRunId(), run.GetEngagementId(), runStatusText(run.GetStatus(), run.GetStopReason()),
			run.GetApprovedSteps(), run.GetMaxSteps(), run.GetRejectedSteps(), run.GetCompletedSteps(),
			run.GetDetectedSteps(), run.GetMissedSteps(), run.GetNoisySteps(), displayTime(run.GetCreatedAt()))
	}
	return w.Flush()
}

func cmdRun(args []string) error {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	grpcAddr := fs.String("grpc", defaultGRPCAddr(), "核心引擎 gRPC 地址")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("用法：engine run <运行 ID>")
	}
	client, conn, err := connect(*grpcAddr)
	if err != nil {
		return err
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	resp, err := client.GetRun(ctx, &pb.GetRunRequest{RunId: fs.Arg(0)})
	if err != nil {
		return describeRPCError(err)
	}
	run := resp.GetRun()
	fmt.Printf("运行 ID：%s\n", run.GetRunId())
	fmt.Printf("授权编号：%s\n", run.GetEngagementId())
	fmt.Printf("运行状态：%s\n", runStatusText(run.GetStatus(), run.GetStopReason()))
	if run.GetStopReason() != "" {
		fmt.Printf("终止原因码：%s\n", run.GetStopReason())
	}
	fmt.Printf("创建时间：%s\n", displayTime(run.GetCreatedAt()))
	if run.GetStoppedAt() != "" {
		fmt.Printf("终止时间：%s\n", displayTime(run.GetStoppedAt()))
	}
	fmt.Printf("授权时间窗：%s 至 %s\n", displayTime(run.GetWindowStart()), displayTime(run.GetWindowEnd()))
	fmt.Printf("所有权验证：%s\n", yesNo(run.GetOwnershipVerified(), "已确认", "未确认"))
	fmt.Printf("目标允许列表：%s\n", strings.Join(run.GetAllowlist(), "、"))
	fmt.Printf("步骤额度：已批准 %d / 总上限 %d / 每分钟上限 %d\n", run.GetApprovedSteps(), run.GetMaxSteps(), run.GetMaxStepsPerMinute())
	fmt.Printf("步骤统计：提案 %d，已拒绝 %d，已完成 %d\n", run.GetProposedSteps(), run.GetRejectedSteps(), run.GetCompletedSteps())
	fmt.Printf("关联统计：detected %d，missed %d，noisy %d\n", run.GetDetectedSteps(), run.GetMissedSteps(), run.GetNoisySteps())
	return nil
}

func cmdSteps(args []string) error {
	fs := flag.NewFlagSet("steps", flag.ContinueOnError)
	grpcAddr := fs.String("grpc", defaultGRPCAddr(), "核心引擎 gRPC 地址")
	jsonOutput := fs.Bool("json", false, "以 JSON 输出")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("用法：engine steps <运行 ID>")
	}
	client, conn, err := connect(*grpcAddr)
	if err != nil {
		return err
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	resp, err := client.ListSteps(ctx, &pb.ListStepsRequest{RunId: fs.Arg(0)})
	if err != nil {
		return describeRPCError(err)
	}
	if *jsonOutput {
		printProto(resp)
		return nil
	}
	if len(resp.GetSteps()) == 0 {
		fmt.Println("该运行暂无步骤提案")
		return nil
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "步骤 ID\t动作\t目标\t状态\t闸门\t分类\t警报数\t修订自")
	for _, step := range resp.GetSteps() {
		gate := step.GetGateResult()
		if gate == "" {
			gate = "—"
		}
		revises := step.GetRevisesStepId()
		if revises == "" {
			revises = "—"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%d\t%s\n",
			step.GetStepId(), step.GetAction(), step.GetTarget(), stepStatusText(step),
			gate, classificationText(step.GetClassification()), len(step.GetAlertIds()), revises)
		if step.GetReasonZh() != "" {
			fmt.Fprintf(w, "  拒绝原因：%s（%s）\n", step.GetReasonZh(), step.GetReasonCode())
		}
	}
	return w.Flush()
}

func cmdCreateRun(args []string) error {
	fs := flag.NewFlagSet("create-run", flag.ContinueOnError)
	grpcAddr := fs.String("grpc", defaultGRPCAddr(), "核心引擎 gRPC 地址")
	engagement := fs.String("engagement", "", "授权编号")
	targets := fs.String("targets", "", "逗号分隔的目标允许列表")
	windowStart := fs.String("window-start", "", "授权时间窗开始（RFC3339 UTC）")
	windowEnd := fs.String("window-end", "", "授权时间窗结束（RFC3339 UTC）")
	ownership := fs.Bool("ownership-verified", false, "确认已完成资产所有权验证")
	maxSteps := fs.Int("max-steps", 0, "单次运行最大批准步骤数，0 表示使用配置默认值")
	maxPerMinute := fs.Int("max-per-minute", 0, "每分钟最大批准步骤数，0 表示使用配置默认值")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	if strings.TrimSpace(*engagement) == "" {
		return errors.New("缺少 --engagement 参数")
	}
	if strings.TrimSpace(*targets) == "" {
		return errors.New("缺少 --targets 参数")
	}
	if strings.TrimSpace(*windowStart) == "" || strings.TrimSpace(*windowEnd) == "" {
		return errors.New("缺少 --window-start 或 --window-end 参数，时间需为 RFC3339 UTC 格式")
	}
	allowlist := make([]string, 0)
	for _, part := range strings.Split(*targets, ",") {
		trimmed := strings.TrimSpace(part)
		if trimmed != "" {
			allowlist = append(allowlist, trimmed)
		}
	}
	client, conn, err := connect(*grpcAddr)
	if err != nil {
		return err
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	resp, err := client.CreateRun(ctx, &pb.CreateRunRequest{
		EngagementId:      strings.TrimSpace(*engagement),
		Allowlist:         allowlist,
		WindowStart:       strings.TrimSpace(*windowStart),
		WindowEnd:         strings.TrimSpace(*windowEnd),
		OwnershipVerified: *ownership,
		MaxSteps:          int32(*maxSteps),
		MaxStepsPerMinute: int32(*maxPerMinute),
	})
	if err != nil {
		return describeRPCError(err)
	}
	fmt.Println(resp.GetMessageZh())
	fmt.Printf("运行 ID：%s\n", resp.GetRun().GetRunId())
	fmt.Printf("授权编号：%s\n", resp.GetRun().GetEngagementId())
	fmt.Printf("步骤额度：总上限 %d，每分钟上限 %d\n", resp.GetRun().GetMaxSteps(), resp.GetRun().GetMaxStepsPerMinute())
	return nil
}

// cmdRestart 按原授权范围重新运行一个已停止的运行，可选覆盖时间窗。
func cmdRestart(args []string) error {
	fs := flag.NewFlagSet("restart", flag.ContinueOnError)
	grpcAddr := fs.String("grpc", defaultGRPCAddr(), "核心引擎 gRPC 地址")
	runID := fs.String("run", "", "要重新运行的已停止运行 ID")
	windowStart := fs.String("window-start", "", "覆盖原时间窗开始（RFC3339 UTC），留空沿用原值")
	windowEnd := fs.String("window-end", "", "覆盖原时间窗结束（RFC3339 UTC），留空沿用原值")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	if strings.TrimSpace(*runID) == "" {
		return errors.New("缺少 --run 参数")
	}
	client, conn, err := connect(*grpcAddr)
	if err != nil {
		return err
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	existing, err := client.GetRun(ctx, &pb.GetRunRequest{RunId: strings.TrimSpace(*runID)})
	if err != nil {
		return describeRPCError(err)
	}
	source := existing.GetRun()
	if source == nil {
		return errors.New("运行不存在")
	}
	if source.GetStatus() != "stopped" {
		return errors.New("运行仍在进行：只有已终止的运行才能重新运行")
	}
	newStart := source.GetWindowStart()
	newEnd := source.GetWindowEnd()
	if strings.TrimSpace(*windowStart) != "" {
		newStart = strings.TrimSpace(*windowStart)
	}
	if strings.TrimSpace(*windowEnd) != "" {
		newEnd = strings.TrimSpace(*windowEnd)
	}
	resp, err := client.CreateRun(ctx, &pb.CreateRunRequest{
		EngagementId:      source.GetEngagementId(),
		Allowlist:         source.GetAllowlist(),
		WindowStart:       newStart,
		WindowEnd:         newEnd,
		OwnershipVerified: source.GetOwnershipVerified(),
		MaxSteps:          source.GetMaxSteps(),
		MaxStepsPerMinute: source.GetMaxStepsPerMinute(),
	})
	if err != nil {
		return describeRPCError(err)
	}
	fmt.Println("已按原授权范围创建新运行（重新运行）")
	fmt.Printf("原运行 ID：%s\n", source.GetRunId())
	fmt.Printf("新运行 ID：%s\n", resp.GetRun().GetRunId())
	fmt.Printf("授权编号：%s\n", resp.GetRun().GetEngagementId())
	fmt.Printf("授权时间窗：%s 至 %s\n", resp.GetRun().GetWindowStart(), resp.GetRun().GetWindowEnd())
	return nil
}

func cmdApprove(args []string) error {
	fs := flag.NewFlagSet("approve", flag.ContinueOnError)
	grpcAddr := fs.String("grpc", defaultGRPCAddr(), "核心引擎 gRPC 地址")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 2 {
		return errors.New("用法：engine approve <运行 ID> <步骤 ID>")
	}
	client, conn, err := connect(*grpcAddr)
	if err != nil {
		return err
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	resp, err := client.ApproveStep(ctx, &pb.ApproveStepRequest{RunId: fs.Arg(0), StepId: fs.Arg(1)})
	if err != nil {
		return describeRPCError(err)
	}
	fmt.Println(resp.GetMessageZh())
	step := resp.GetStep()
	fmt.Printf("步骤 ID：%s\n", step.GetStepId())
	fmt.Printf("步骤状态：%s\n", stepStatusText(step))
	if step.GetReasonZh() != "" {
		fmt.Printf("拒绝原因：%s（%s）\n", step.GetReasonZh(), step.GetReasonCode())
	}
	if step.GetGateResult() != "" {
		fmt.Printf("闸门判定：%s\n", step.GetGateResult())
	}
	return nil
}

func cmdPlan(args []string) error {
	fs := flag.NewFlagSet("plan", flag.ContinueOnError)
	grpcAddr := fs.String("grpc", defaultGRPCAddr(), "核心引擎 gRPC 地址")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("用法：engine plan <运行 ID>")
	}
	client, conn, err := connect(*grpcAddr)
	if err != nil {
		return err
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	resp, err := client.PlanRun(ctx, &pb.PlanRunRequest{RunId: fs.Arg(0)})
	if err != nil {
		return describeRPCError(err)
	}
	fmt.Println(resp.GetMessageZh())
	return nil
}

func cmdTelemetry(args []string) error {
	fs := flag.NewFlagSet("telemetry", flag.ContinueOnError)
	grpcAddr := fs.String("grpc", defaultGRPCAddr(), "核心引擎 gRPC 地址")
	runID := fs.String("run", "", "运行 ID")
	alertID := fs.String("alert", "", "警报 ID")
	stepID := fs.String("step", "", "关联步骤 ID，背景警报留空")
	observedAt := fs.String("observed-at", "", "观测时间（RFC3339 或 now）")
	source := fs.String("source", "", "警报来源")
	rule := fs.String("rule", "", "触发规则")
	message := fs.String("message", "", "警报描述")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	if strings.TrimSpace(*runID) == "" || strings.TrimSpace(*alertID) == "" {
		return errors.New("缺少 --run 或 --alert 参数")
	}
	if strings.TrimSpace(*observedAt) == "" || strings.TrimSpace(*source) == "" || strings.TrimSpace(*rule) == "" {
		return errors.New("缺少 --observed-at、--source 或 --rule 参数")
	}
	observed := strings.TrimSpace(*observedAt)
	if strings.EqualFold(observed, "now") {
		observed = time.Now().UTC().Format(time.RFC3339Nano)
	}
	client, conn, err := connect(*grpcAddr)
	if err != nil {
		return err
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	resp, err := client.ImportTelemetry(ctx, &pb.ImportTelemetryRequest{
		RunId:      strings.TrimSpace(*runID),
		AlertId:    strings.TrimSpace(*alertID),
		StepId:     strings.TrimSpace(*stepID),
		ObservedAt: observed,
		Source:     strings.TrimSpace(*source),
		Rule:       strings.TrimSpace(*rule),
		Message:    *message,
	})
	if err != nil {
		return describeRPCError(err)
	}
	fmt.Println(resp.GetMessageZh())
	fmt.Printf("警报 ID：%s\n", resp.GetAlertId())
	fmt.Printf("是否重复：%s\n", yesNo(resp.GetDuplicate(), "是", "否"))
	return nil
}

func cmdKillSwitch(args []string) error {
	fs := flag.NewFlagSet("kill-switch", flag.ContinueOnError)
	grpcAddr := fs.String("grpc", defaultGRPCAddr(), "核心引擎 gRPC 地址")
	runID := fs.String("run", "", "仅终止指定运行，留空表示终止全部活跃运行")
	confirm := fs.Bool("confirm", false, "确认触发 Kill switch")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	if !*confirm {
		return errors.New("Kill switch 操作需要显式传入 --confirm 以确认终止运行")
	}
	client, conn, err := connect(*grpcAddr)
	if err != nil {
		return err
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	resp, err := client.TriggerKillSwitch(ctx, &pb.TriggerKillSwitchRequest{RunId: strings.TrimSpace(*runID), Confirmed: true})
	if err != nil {
		return describeRPCError(err)
	}
	fmt.Println(resp.GetMessageZh())
	fmt.Printf("已终止运行数：%d\n", resp.GetStoppedRuns())
	return nil
}

func cmdStream(args []string) error {
	fs := flag.NewFlagSet("stream", flag.ContinueOnError)
	grpcAddr := fs.String("grpc", defaultGRPCAddr(), "核心引擎 gRPC 地址")
	runID := fs.String("run", "", "仅订阅指定运行的事件，留空表示订阅全部")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	client, conn, err := connect(*grpcAddr)
	if err != nil {
		return err
	}
	defer conn.Close()
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	stream, err := client.StreamEvents(ctx, &pb.StreamEventsRequest{RunId: strings.TrimSpace(*runID)})
	if err != nil {
		return describeRPCError(err)
	}
	fmt.Println("已连接事件流，按 Ctrl+C 退出")
	for {
		event, recvErr := stream.Recv()
		if recvErr != nil {
			if errors.Is(recvErr, io.EOF) || ctx.Err() != nil {
				fmt.Println("事件流已结束")
				return nil
			}
			return describeRPCError(recvErr)
		}
		fmt.Printf("[%s] 流 %s 版本 %d 事件 %s\n", displayTime(event.GetRecordedAt()), event.GetStreamId(), event.GetVersion(), event.GetType())
		fmt.Printf("  %s\n", event.GetPayloadJson())
	}
}

func cmdProjections(args []string) error {
	fs := flag.NewFlagSet("projections", flag.ContinueOnError)
	grpcAddr := fs.String("grpc", defaultGRPCAddr(), "核心引擎 gRPC 地址")
	runID := fs.String("run", "", "运行 ID，留空表示全部运行")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("用法：engine projections <timeline|findings|coverage> [--run <运行 ID>]")
	}
	client, conn, err := connect(*grpcAddr)
	if err != nil {
		return err
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var raw string
	switch fs.Arg(0) {
	case "timeline":
		resp, callErr := client.GetTimeline(ctx, &pb.GetTimelineRequest{RunId: *runID})
		if callErr != nil {
			return describeRPCError(callErr)
		}
		raw = resp.GetJson()
	case "findings":
		resp, callErr := client.GetFindings(ctx, &pb.GetFindingsRequest{RunId: *runID})
		if callErr != nil {
			return describeRPCError(callErr)
		}
		raw = resp.GetJson()
	case "coverage":
		resp, callErr := client.GetCoverage(ctx, &pb.GetCoverageRequest{RunId: *runID})
		if callErr != nil {
			return describeRPCError(callErr)
		}
		raw = resp.GetJson()
	default:
		return errors.New("投影类型无效，可选值为 timeline、findings、coverage")
	}
	var indented json.RawMessage
	if err := json.Unmarshal([]byte(raw), &indented); err != nil {
		return fmt.Errorf("投影数据解析失败：%w", err)
	}
	pretty, err := json.MarshalIndent(indented, "", "  ")
	if err != nil {
		return fmt.Errorf("格式化投影数据失败：%w", err)
	}
	fmt.Println(string(pretty))
	return nil
}
