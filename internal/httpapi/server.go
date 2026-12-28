package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "nezha_cyber_offsec/internal/grpcapi/pb"
	"nezha_cyber_offsec/web"
)

type okResponse struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type errorResponse struct {
	OK      bool   `json:"ok"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type Server struct {
	client pb.EngineClient
}

func NewRouter(client pb.EngineClient) (*gin.Engine, error) {
	gin.SetMode(gin.ReleaseMode)
	router := gin.New()
	server := &Server{client: client}
	router.Use(server.recoveryMiddleware(), server.requestLogMiddleware(), bodyLimitMiddleware(2<<20))
	api := router.Group("/api/v1")
	{
		api.GET("/status", server.handleStatus)
		api.GET("/runs", server.handleListRuns)
		api.POST("/runs", server.handleCreateRun)
		api.GET("/runs/:id", server.handleGetRun)
		api.POST("/runs/:id/restart", server.handleRestartRun)
		api.GET("/runs/:id/steps", server.handleListSteps)
		api.POST("/runs/:id/steps/:step_id/approve", server.handleApproveStep)
		api.POST("/runs/:id/plan", server.handlePlanRun)
		api.POST("/telemetry", server.handleImportTelemetry)
		api.POST("/kill-switch", server.handleKillSwitch)
		api.GET("/events", server.handleEvents)
		api.GET("/projections/:name", server.handleProjection)
	}
	if err := registerStatic(router); err != nil {
		return nil, err
	}
	return router, nil
}

func (s *Server) recoveryMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if recovered := recover(); recovered != nil {
				slog.Error("HTTP 请求处理发生异常", "method", c.Request.Method, "path", c.Request.URL.Path)
				c.AbortWithStatusJSON(http.StatusInternalServerError, errorResponse{OK: false, Code: "internal_error", Message: "服务器内部错误"})
			}
		}()
		c.Next()
	}
}

func (s *Server) requestLogMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		started := time.Now()
		c.Next()
		slog.Info("HTTP 请求",
			"method", c.Request.Method,
			"path", c.Request.URL.Path,
			"status", c.Writer.Status(),
			"elapsed_ms", time.Since(started).Milliseconds(),
		)
	}
}

func bodyLimitMiddleware(limit int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Body != nil {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
		}
		c.Next()
	}
}

func respondOK(c *gin.Context, message string, data any) {
	if message == "" {
		message = "请求成功"
	}
	c.JSON(http.StatusOK, okResponse{OK: true, Message: message, Data: data})
}

func grpcCodeHTTP(code codes.Code) (int, string, string) {
	switch code {
	case codes.InvalidArgument:
		return http.StatusBadRequest, "invalid_argument", "请求参数无效"
	case codes.NotFound:
		return http.StatusNotFound, "not_found", "请求的资源不存在"
	case codes.FailedPrecondition:
		return http.StatusConflict, "failed_precondition", "当前状态不允许执行该操作"
	case codes.Aborted:
		return http.StatusConflict, "aborted", "并发冲突，请重试"
	case codes.Unavailable:
		return http.StatusServiceUnavailable, "unavailable", "核心引擎服务暂不可用，请确认引擎服务已启动"
	case codes.DeadlineExceeded:
		return http.StatusGatewayTimeout, "deadline_exceeded", "核心引擎请求超时"
	case codes.Canceled:
		return 499, "canceled", "请求已取消"
	default:
		return http.StatusInternalServerError, "internal_error", "服务器内部错误"
	}
}

func respondGRPCError(c *gin.Context, err error) {
	st, ok := status.FromError(err)
	if !ok {
		if errors.Is(err, context.DeadlineExceeded) {
			c.JSON(http.StatusGatewayTimeout, errorResponse{OK: false, Code: "deadline_exceeded", Message: "核心引擎请求超时"})
			return
		}
		if errors.Is(err, context.Canceled) {
			c.JSON(499, errorResponse{OK: false, Code: "canceled", Message: "请求已取消"})
			return
		}
		c.JSON(http.StatusInternalServerError, errorResponse{OK: false, Code: "internal_error", Message: "服务器内部错误"})
		return
	}
	httpStatus, codeText, fallback := grpcCodeHTTP(st.Code())
	message := st.Message()
	if message == "" || !containsChinese(message) {
		message = fallback
	}
	c.JSON(httpStatus, errorResponse{OK: false, Code: codeText, Message: message})
}

func containsChinese(text string) bool {
	for _, r := range text {
		if r >= 0x4E00 && r <= 0x9FFF {
			return true
		}
	}
	return false
}

func (s *Server) handleStatus(c *gin.Context) {
	resp, err := s.client.GetStatus(c.Request.Context(), &pb.GetStatusRequest{})
	if err != nil {
		respondGRPCError(c, err)
		return
	}
	respondOK(c, "服务状态获取成功", resp)
}

func (s *Server) handleListRuns(c *gin.Context) {
	resp, err := s.client.ListRuns(c.Request.Context(), &pb.ListRunsRequest{})
	if err != nil {
		respondGRPCError(c, err)
		return
	}
	runs := resp.GetRuns()
	if runs == nil {
		runs = []*pb.RunSummary{}
	}
	respondOK(c, "运行列表获取成功", gin.H{"runs": runs})
}

type createRunBody struct {
	EngagementID      string   `json:"engagement_id"`
	Allowlist         []string `json:"allowlist"`
	WindowStart       string   `json:"window_start"`
	WindowEnd         string   `json:"window_end"`
	OwnershipVerified bool     `json:"ownership_verified"`
	MaxSteps          int32    `json:"max_steps"`
	MaxStepsPerMinute int32    `json:"max_steps_per_minute"`
}

func (s *Server) handleCreateRun(c *gin.Context) {
	var body createRunBody
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, errorResponse{OK: false, Code: "invalid_request", Message: "请求体不是合法的 JSON"})
		return
	}
	resp, err := s.client.CreateRun(c.Request.Context(), &pb.CreateRunRequest{
		EngagementId:      body.EngagementID,
		Allowlist:         body.Allowlist,
		WindowStart:       body.WindowStart,
		WindowEnd:         body.WindowEnd,
		OwnershipVerified: body.OwnershipVerified,
		MaxSteps:          body.MaxSteps,
		MaxStepsPerMinute: body.MaxStepsPerMinute,
	})
	if err != nil {
		respondGRPCError(c, err)
		return
	}
	respondOK(c, resp.GetMessageZh(), gin.H{"run": resp.GetRun()})
}

func (s *Server) handleGetRun(c *gin.Context) {
	resp, err := s.client.GetRun(c.Request.Context(), &pb.GetRunRequest{RunId: c.Param("id")})
	if err != nil {
		respondGRPCError(c, err)
		return
	}
	respondOK(c, "运行详情获取成功", gin.H{"run": resp.GetRun()})
}

// handleRestartRun 按原授权范围重新运行一个已停止的运行；可选覆盖时间窗。
func (s *Server) handleRestartRun(c *gin.Context) {
	runID := c.Param("id")
	existing, err := s.client.GetRun(c.Request.Context(), &pb.GetRunRequest{RunId: runID})
	if err != nil {
		respondGRPCError(c, err)
		return
	}
	source := existing.GetRun()
	if source == nil {
		c.JSON(http.StatusNotFound, errorResponse{OK: false, Code: "not_found", Message: "运行不存在"})
		return
	}
	if source.GetStatus() != "stopped" {
		c.JSON(http.StatusConflict, errorResponse{OK: false, Code: "run_not_stopped", Message: "运行仍在进行：只有已终止的运行才能重新运行"})
		return
	}
	windowStart := source.GetWindowStart()
	windowEnd := source.GetWindowEnd()
	if c.Request.ContentLength > 0 {
		var body createRunBody
		if err := c.ShouldBindJSON(&body); err != nil {
			c.JSON(http.StatusBadRequest, errorResponse{OK: false, Code: "invalid_request", Message: "请求体不是合法的 JSON"})
			return
		}
		if body.WindowStart != "" {
			windowStart = body.WindowStart
		}
		if body.WindowEnd != "" {
			windowEnd = body.WindowEnd
		}
	}
	resp, err := s.client.CreateRun(c.Request.Context(), &pb.CreateRunRequest{
		EngagementId:      source.GetEngagementId(),
		Allowlist:         source.GetAllowlist(),
		WindowStart:       windowStart,
		WindowEnd:         windowEnd,
		OwnershipVerified: source.GetOwnershipVerified(),
		MaxSteps:          source.GetMaxSteps(),
		MaxStepsPerMinute: source.GetMaxStepsPerMinute(),
	})
	if err != nil {
		respondGRPCError(c, err)
		return
	}
	respondOK(c, "已按原授权范围创建新运行", gin.H{"run": resp.GetRun(), "source_run_id": runID})
}

func (s *Server) handleListSteps(c *gin.Context) {
	resp, err := s.client.ListSteps(c.Request.Context(), &pb.ListStepsRequest{RunId: c.Param("id")})
	if err != nil {
		respondGRPCError(c, err)
		return
	}
	steps := resp.GetSteps()
	if steps == nil {
		steps = []*pb.Step{}
	}
	respondOK(c, "步骤列表获取成功", gin.H{
		"run_id":      resp.GetRunId(),
		"run_status":  resp.GetRunStatus(),
		"stop_reason": resp.GetStopReason(),
		"steps":       steps,
	})
}

func (s *Server) handleApproveStep(c *gin.Context) {
	resp, err := s.client.ApproveStep(c.Request.Context(), &pb.ApproveStepRequest{
		RunId:  c.Param("id"),
		StepId: c.Param("step_id"),
	})
	if err != nil {
		respondGRPCError(c, err)
		return
	}
	respondOK(c, resp.GetMessageZh(), gin.H{"step": resp.GetStep()})
}

func (s *Server) handlePlanRun(c *gin.Context) {
	resp, err := s.client.PlanRun(c.Request.Context(), &pb.PlanRunRequest{RunId: c.Param("id")})
	if err != nil {
		respondGRPCError(c, err)
		return
	}
	respondOK(c, resp.GetMessageZh(), gin.H{"accepted": resp.GetAccepted()})
}

type telemetryBody struct {
	RunID      string `json:"run_id"`
	AlertID    string `json:"alert_id"`
	StepID     string `json:"step_id"`
	ObservedAt string `json:"observed_at"`
	Source     string `json:"source"`
	Rule       string `json:"rule"`
	Message    string `json:"message"`
}

func (s *Server) handleImportTelemetry(c *gin.Context) {
	var body telemetryBody
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, errorResponse{OK: false, Code: "invalid_request", Message: "请求体不是合法的 JSON"})
		return
	}
	resp, err := s.client.ImportTelemetry(c.Request.Context(), &pb.ImportTelemetryRequest{
		RunId:      body.RunID,
		AlertId:    body.AlertID,
		StepId:     body.StepID,
		ObservedAt: body.ObservedAt,
		Source:     body.Source,
		Rule:       body.Rule,
		Message:    body.Message,
	})
	if err != nil {
		respondGRPCError(c, err)
		return
	}
	respondOK(c, resp.GetMessageZh(), gin.H{"alert_id": resp.GetAlertId(), "duplicate": resp.GetDuplicate()})
}

type killSwitchBody struct {
	RunID     string `json:"run_id"`
	Confirmed bool   `json:"confirmed"`
}

func (s *Server) handleKillSwitch(c *gin.Context) {
	var body killSwitchBody
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, errorResponse{OK: false, Code: "invalid_request", Message: "请求体不是合法的 JSON"})
		return
	}
	resp, err := s.client.TriggerKillSwitch(c.Request.Context(), &pb.TriggerKillSwitchRequest{
		RunId:     body.RunID,
		Confirmed: body.Confirmed,
	})
	if err != nil {
		respondGRPCError(c, err)
		return
	}
	respondOK(c, resp.GetMessageZh(), gin.H{
		"triggered":    resp.GetTriggered(),
		"stopped_runs": resp.GetStoppedRuns(),
	})
}

func (s *Server) handleProjection(c *gin.Context) {
	name := c.Param("name")
	runID := c.Query("run_id")
	ctx := c.Request.Context()
	var raw string
	switch name {
	case "timeline":
		resp, callErr := s.client.GetTimeline(ctx, &pb.GetTimelineRequest{RunId: runID})
		if callErr != nil {
			respondGRPCError(c, callErr)
			return
		}
		raw = resp.GetJson()
	case "findings":
		resp, callErr := s.client.GetFindings(ctx, &pb.GetFindingsRequest{RunId: runID})
		if callErr != nil {
			respondGRPCError(c, callErr)
			return
		}
		raw = resp.GetJson()
	case "coverage":
		resp, callErr := s.client.GetCoverage(ctx, &pb.GetCoverageRequest{RunId: runID})
		if callErr != nil {
			respondGRPCError(c, callErr)
			return
		}
		raw = resp.GetJson()
	default:
		c.JSON(http.StatusNotFound, errorResponse{OK: false, Code: "not_found", Message: "投影类型不存在，可选值为 timeline、findings、coverage"})
		return
	}
	var data json.RawMessage
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		c.JSON(http.StatusInternalServerError, errorResponse{OK: false, Code: "internal_error", Message: "投影数据解析失败"})
		return
	}
	respondOK(c, "投影数据获取成功", data)
}

type streamResult struct {
	event *pb.Event
	err   error
}

func (s *Server) handleEvents(c *gin.Context) {
	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()
	stream, err := s.client.StreamEvents(ctx, &pb.StreamEventsRequest{RunId: c.Query("run_id")})
	if err != nil {
		respondGRPCError(c, err)
		return
	}
	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		c.JSON(http.StatusInternalServerError, errorResponse{OK: false, Code: "internal_error", Message: "当前服务不支持事件流推送"})
		return
	}
	header := c.Writer.Header()
	header.Set("Content-Type", "text/event-stream; charset=utf-8")
	header.Set("Cache-Control", "no-cache")
	header.Set("Connection", "keep-alive")
	header.Set("X-Accel-Buffering", "no")
	c.Writer.WriteHeader(http.StatusOK)
	ready, _ := json.Marshal(gin.H{"message_zh": "已连接到实时事件流"})
	fmt.Fprintf(c.Writer, "event: ready\ndata: %s\n\n", ready)
	flusher.Flush()

	results := make(chan streamResult, 32)
	go func() {
		for {
			ev, recvErr := stream.Recv()
			select {
			case results <- streamResult{event: ev, err: recvErr}:
			case <-ctx.Done():
				return
			}
			if recvErr != nil {
				return
			}
		}
	}()

	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-c.Request.Context().Done():
			return
		case <-heartbeat.C:
			fmt.Fprint(c.Writer, ": 心跳\n\n")
			flusher.Flush()
		case result := <-results:
			if result.err != nil {
				if !errors.Is(result.err, io.EOF) {
					slog.Debug("事件流已结束", "reason", result.err.Error())
				}
				return
			}
			payload, marshalErr := json.Marshal(result.event)
			if marshalErr != nil {
				continue
			}
			fmt.Fprintf(c.Writer, "event: engine-event\ndata: %s\n\n", payload)
			flusher.Flush()
		}
	}
}

func registerStatic(router *gin.Engine) error {
	dist, err := web.Dist()
	if err != nil {
		return fmt.Errorf("加载内嵌前端资源失败：%w", err)
	}
	fileServer := http.FileServer(http.FS(dist))
	router.NoRoute(func(c *gin.Context) {
		requestPath := c.Request.URL.Path
		if strings.HasPrefix(requestPath, "/api/") {
			c.JSON(http.StatusNotFound, errorResponse{OK: false, Code: "not_found", Message: "接口不存在"})
			return
		}
		cleaned := strings.TrimPrefix(path.Clean("/"+requestPath), "/")
		if cleaned != "" && cleaned != "." {
			if info, statErr := fs.Stat(dist, cleaned); statErr == nil && !info.IsDir() {
				if strings.HasPrefix(cleaned, "assets/") {
					c.Header("Cache-Control", "public, max-age=31536000, immutable")
				} else {
					c.Header("Cache-Control", "no-cache")
				}
				fileServer.ServeHTTP(c.Writer, c.Request)
				return
			}
		}
		index, readErr := fs.ReadFile(dist, "index.html")
		if readErr != nil {
			c.String(http.StatusInternalServerError, "前端资源缺失")
			return
		}
		c.Header("Cache-Control", "no-cache")
		c.Data(http.StatusOK, "text/html; charset=utf-8", index)
	})
	return nil
}
