package grpcapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"nezha_cyber_offsec/internal/app"
	"nezha_cyber_offsec/internal/domain"
	"nezha_cyber_offsec/internal/eventstore"
	pb "nezha_cyber_offsec/internal/grpcapi/pb"
)

const Version = "1.0.0"

type Server struct {
	pb.UnimplementedEngineServer
	engine *app.Engine
}

func NewServer(engine *app.Engine) *Server {
	return &Server{engine: engine}
}

func Register(server *grpc.Server, impl *Server) {
	pb.RegisterEngineServer(server, impl)
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func parseTimeField(value, field string) (time.Time, error) {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("%s格式无效，需为 RFC3339 UTC 时间", field)
	}
	return parsed.UTC(), nil
}

func mapError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) {
		return status.Error(codes.Canceled, "请求已取消")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return status.Error(codes.DeadlineExceeded, "请求超时")
	}
	switch {
	case errors.Is(err, app.ErrRunNotFound):
		return status.Error(codes.NotFound, err.Error())
	case errors.Is(err, app.ErrStepNotFound):
		return status.Error(codes.NotFound, err.Error())
	case errors.Is(err, app.ErrRunStopped):
		return status.Error(codes.FailedPrecondition, err.Error())
	case errors.Is(err, app.ErrKillSwitchActive):
		return status.Error(codes.FailedPrecondition, err.Error())
	case app.IsValidationError(err):
		return status.Error(codes.InvalidArgument, err.Error())
	case eventstore.IsVersionConflict(err):
		return status.Error(codes.Aborted, err.Error())
	default:
		return status.Error(codes.Internal, "服务器内部错误")
	}
}

func buildRunSummary(run *domain.Run) *pb.RunSummary {
	statusText := "active"
	if run.Stopped {
		statusText = "stopped"
	}
	rejected := 0
	completed := 0
	detected := 0
	missed := 0
	noisy := 0
	for _, step := range run.Steps {
		switch step.Status {
		case domain.StepStatusRejected:
			rejected++
		case domain.StepStatusCompleted:
			completed++
		}
		if step.Correlation != nil {
			switch step.Correlation.Classification {
			case domain.ClassificationDetected:
				detected++
			case domain.ClassificationMissed:
				missed++
			case domain.ClassificationNoisy:
				noisy++
			}
		}
	}
	allowlist := append([]string{}, run.Scope.Allowlist...)
	return &pb.RunSummary{
		RunId:             run.ID,
		EngagementId:      run.EngagementID,
		Status:            statusText,
		StopReason:        run.StopReason,
		CreatedAt:         formatTime(run.CreatedAt),
		StoppedAt:         formatTime(run.StoppedAt),
		Allowlist:         allowlist,
		WindowStart:       formatTime(run.Scope.Window.Start),
		WindowEnd:         formatTime(run.Scope.Window.End),
		OwnershipVerified: run.Scope.OwnershipVerified,
		MaxSteps:          int32(run.Scope.MaxSteps),
		MaxStepsPerMinute: int32(run.Scope.MaxStepsPerMinute),
		ApprovedSteps:     int32(len(run.Approvals)),
		RejectedSteps:     int32(rejected),
		CompletedSteps:    int32(completed),
		ProposedSteps:     int32(len(run.StepOrder)),
		DetectedSteps:     int32(detected),
		MissedSteps:       int32(missed),
		NoisySteps:        int32(noisy),
	}
}

func buildStep(step *domain.Step, runID string) *pb.Step {
	out := &pb.Step{
		StepId:          step.StepID,
		RunId:           runID,
		ProposalId:      step.ProposalID,
		Agent:           step.Agent,
		Action:          step.Action,
		Target:          step.Target,
		Rationale:       step.Rationale,
		ExpectedSignals: append([]string{}, step.ExpectedSignals...),
		Status:          step.Status,
		ProposedAt:      formatTime(step.ProposedAt),
		ApprovedAt:      formatTime(step.ApprovedAt),
		RejectedAt:      formatTime(step.RejectedAt),
		ReasonCode:      step.ReasonCode,
		ReasonZh:        step.ReasonZh,
		CompletedAt:     formatTime(step.CompletedAt),
		RevisesStepId:   step.RevisesStepID,
	}
	if step.Gate.Result != "" {
		out.GateResult = step.Gate.Result
		if raw, err := json.Marshal(step.Gate); err == nil {
			out.GateSummaryJson = string(raw)
		}
	}
	if step.Receipt != nil {
		out.ReceiptStatus = step.Receipt.Status
		out.ReceiptElapsedMs = step.Receipt.ElapsedMS
		out.ReceiptSimulated = step.Receipt.Simulated
	}
	if step.Correlation != nil {
		out.Classification = step.Correlation.Classification
		out.AlertIds = append([]string{}, step.Correlation.AlertIDs...)
		out.CorrelatedAt = formatTime(step.Correlation.CorrelatedAt)
		out.WindowStart = formatTime(step.Correlation.Window.Start)
		out.WindowEnd = formatTime(step.Correlation.Window.End)
	}
	return out
}

func (s *Server) ListRuns(ctx context.Context, req *pb.ListRunsRequest) (*pb.ListRunsResponse, error) {
	runs, err := s.engine.Service().ListRuns(ctx)
	if err != nil {
		return nil, mapError(err)
	}
	resp := &pb.ListRunsResponse{Runs: make([]*pb.RunSummary, 0, len(runs))}
	for _, run := range runs {
		resp.Runs = append(resp.Runs, buildRunSummary(run))
	}
	return resp, nil
}

func (s *Server) CreateRun(ctx context.Context, req *pb.CreateRunRequest) (*pb.CreateRunResponse, error) {
	windowStart, err := parseTimeField(req.GetWindowStart(), "授权时间窗开始时间")
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	windowEnd, err := parseTimeField(req.GetWindowEnd(), "授权时间窗结束时间")
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	run, err := s.engine.Service().CreateRun(ctx, app.CreateRunInput{
		EngagementID:      req.GetEngagementId(),
		Allowlist:         req.GetAllowlist(),
		WindowStart:       windowStart,
		WindowEnd:         windowEnd,
		OwnershipVerified: req.GetOwnershipVerified(),
		MaxSteps:          int(req.GetMaxSteps()),
		MaxStepsPerMinute: int(req.GetMaxStepsPerMinute()),
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &pb.CreateRunResponse{Run: buildRunSummary(run), MessageZh: "授权运行已创建，规划子代理正在生成提案"}, nil
}

func (s *Server) GetRun(ctx context.Context, req *pb.GetRunRequest) (*pb.GetRunResponse, error) {
	run, err := s.engine.Service().LoadRun(ctx, req.GetRunId())
	if err != nil {
		return nil, mapError(err)
	}
	return &pb.GetRunResponse{Run: buildRunSummary(run)}, nil
}

func (s *Server) ListSteps(ctx context.Context, req *pb.ListStepsRequest) (*pb.ListStepsResponse, error) {
	run, err := s.engine.Service().LoadRun(ctx, req.GetRunId())
	if err != nil {
		return nil, mapError(err)
	}
	statusText := "active"
	if run.Stopped {
		statusText = "stopped"
	}
	resp := &pb.ListStepsResponse{
		RunId:      run.ID,
		RunStatus:  statusText,
		StopReason: run.StopReason,
		Steps:      make([]*pb.Step, 0, len(run.StepOrder)),
	}
	for _, stepID := range run.StepOrder {
		step, exists := run.Steps[stepID]
		if !exists {
			continue
		}
		resp.Steps = append(resp.Steps, buildStep(step, run.ID))
	}
	return resp, nil
}

func (s *Server) ApproveStep(ctx context.Context, req *pb.ApproveStepRequest) (*pb.ApproveStepResponse, error) {
	step, err := s.engine.Service().ApproveStep(ctx, req.GetRunId(), req.GetStepId())
	if err != nil {
		return nil, mapError(err)
	}
	message := "步骤状态未发生变化"
	switch step.Status {
	case domain.StepStatusApproved:
		message = "步骤已通过策略闸门并批准执行"
	case domain.StepStatusRejected:
		message = "步骤被策略闸门拒绝：" + step.ReasonZh
	case domain.StepStatusCompleted:
		message = "步骤已完成，无需重复审批"
	}
	return &pb.ApproveStepResponse{Step: buildStep(step, req.GetRunId()), MessageZh: message}, nil
}

func (s *Server) PlanRun(ctx context.Context, req *pb.PlanRunRequest) (*pb.PlanRunResponse, error) {
	if err := s.engine.TriggerPlan(ctx, req.GetRunId()); err != nil {
		return nil, mapError(err)
	}
	return &pb.PlanRunResponse{Accepted: true, MessageZh: "已触发规划子代理"}, nil
}

func (s *Server) ImportTelemetry(ctx context.Context, req *pb.ImportTelemetryRequest) (*pb.ImportTelemetryResponse, error) {
	observedAt, err := parseTimeField(req.GetObservedAt(), "观测时间")
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	result, err := s.engine.Service().ImportTelemetry(ctx, app.ImportTelemetryInput{
		RunID:      req.GetRunId(),
		AlertID:    req.GetAlertId(),
		StepID:     req.GetStepId(),
		ObservedAt: observedAt,
		Source:     req.GetSource(),
		Rule:       req.GetRule(),
		Message:    req.GetMessage(),
	})
	if err != nil {
		return nil, mapError(err)
	}
	message := "遥测警报已导入"
	if result.Duplicate {
		message = "警报已存在，忽略重复导入"
	}
	return &pb.ImportTelemetryResponse{AlertId: result.AlertID, Duplicate: result.Duplicate, MessageZh: message}, nil
}

func (s *Server) TriggerKillSwitch(ctx context.Context, req *pb.TriggerKillSwitchRequest) (*pb.TriggerKillSwitchResponse, error) {
	if !req.GetConfirmed() {
		return nil, status.Error(codes.InvalidArgument, "Kill switch 操作需要确认")
	}
	stopped, err := s.engine.Service().TriggerKillSwitch(ctx, req.GetRunId())
	if err != nil {
		return nil, mapError(err)
	}
	message := fmt.Sprintf("Kill switch 已触发，已终止 %d 个运行", stopped)
	if req.GetRunId() != "" {
		if stopped > 0 {
			message = "已通过 Kill switch 终止指定运行"
		} else {
			message = "指定运行已处于终止状态"
		}
	}
	return &pb.TriggerKillSwitchResponse{Triggered: true, StoppedRuns: int32(stopped), MessageZh: message}, nil
}

func (s *Server) StreamEvents(req *pb.StreamEventsRequest, stream pb.Engine_StreamEventsServer) error {
	ctx := stream.Context()
	eventsCh, cancel := s.engine.SubscribeEvents(256)
	defer cancel()
	filterRun := req.GetRunId()
	for {
		select {
		case <-ctx.Done():
			return nil
		case ev, ok := <-eventsCh:
			if !ok {
				return nil
			}
			if filterRun != "" && ev.StreamID != domain.StreamRunPrefix+filterRun {
				continue
			}
			message := &pb.Event{
				Id:          ev.ID,
				StreamId:    ev.StreamID,
				Version:     ev.Version,
				Type:        ev.Type,
				PayloadJson: string(ev.Payload),
				RecordedAt:  formatTime(ev.RecordedAt),
			}
			if err := stream.Send(message); err != nil {
				return err
			}
		}
	}
}

func (s *Server) GetTimeline(ctx context.Context, req *pb.GetTimelineRequest) (*pb.GetTimelineResponse, error) {
	view := s.engine.Projections().Timeline(req.GetRunId())
	raw, err := json.Marshal(view)
	if err != nil {
		return nil, status.Error(codes.Internal, "序列化时间线投影失败")
	}
	return &pb.GetTimelineResponse{RunId: req.GetRunId(), Json: string(raw)}, nil
}

func (s *Server) GetFindings(ctx context.Context, req *pb.GetFindingsRequest) (*pb.GetFindingsResponse, error) {
	view := s.engine.Projections().Findings(req.GetRunId())
	raw, err := json.Marshal(view)
	if err != nil {
		return nil, status.Error(codes.Internal, "序列化发现投影失败")
	}
	return &pb.GetFindingsResponse{RunId: req.GetRunId(), Json: string(raw)}, nil
}

func (s *Server) GetCoverage(ctx context.Context, req *pb.GetCoverageRequest) (*pb.GetCoverageResponse, error) {
	view := s.engine.Projections().Coverage(req.GetRunId())
	raw, err := json.Marshal(view)
	if err != nil {
		return nil, status.Error(codes.Internal, "序列化覆盖投影失败")
	}
	return &pb.GetCoverageResponse{RunId: req.GetRunId(), Json: string(raw)}, nil
}

func (s *Server) GetStatus(ctx context.Context, req *pb.GetStatusRequest) (*pb.GetStatusResponse, error) {
	killActive := s.engine.Service().KillSwitchActive()
	activeRuns, err := s.engine.Service().ActiveRunCount(ctx)
	if err != nil {
		return nil, mapError(err)
	}
	statusZh := "运行中"
	if killActive {
		statusZh = "Kill switch 已触发"
	}
	return &pb.GetStatusResponse{
		KillSwitchActive: killActive,
		ActiveRuns:       int32(activeRuns),
		StatusZh:         statusZh,
		Version:          Version,
	}, nil
}
