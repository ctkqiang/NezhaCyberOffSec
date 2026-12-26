package enginev1

import (
	protoreflect "google.golang.org/protobuf/reflect/protoreflect"
	protoimpl "google.golang.org/protobuf/runtime/protoimpl"
	reflect "reflect"
	sync "sync"
	unsafe "unsafe"
)

const (
	_ = protoimpl.EnforceVersion(20 - protoimpl.MinVersion)
	_ = protoimpl.EnforceVersion(protoimpl.MaxVersion - 20)
)

type Event struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	Id            string                 `protobuf:"bytes,1,opt,name=id,proto3" json:"id,omitempty"`
	StreamId      string                 `protobuf:"bytes,2,opt,name=stream_id,json=streamId,proto3" json:"stream_id,omitempty"`
	Version       int64                  `protobuf:"varint,3,opt,name=version,proto3" json:"version,omitempty"`
	Type          string                 `protobuf:"bytes,4,opt,name=type,proto3" json:"type,omitempty"`
	PayloadJson   string                 `protobuf:"bytes,5,opt,name=payload_json,json=payloadJson,proto3" json:"payload_json,omitempty"`
	RecordedAt    string                 `protobuf:"bytes,6,opt,name=recorded_at,json=recordedAt,proto3" json:"recorded_at,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *Event) Reset() {
	*x = Event{}
	mi := &file_engine_v1_engine_proto_msgTypes[0]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}
func (x *Event) String() string {
	return protoimpl.X.MessageStringOf(x)
}
func (*Event) ProtoMessage() {}
func (x *Event) ProtoReflect() protoreflect.Message {
	mi := &file_engine_v1_engine_proto_msgTypes[0]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}
func (*Event) Descriptor() ([]byte, []int) {
	return file_engine_v1_engine_proto_rawDescGZIP(), []int{0}
}
func (x *Event) GetId() string {
	if x != nil {
		return x.Id
	}
	return ""
}
func (x *Event) GetStreamId() string {
	if x != nil {
		return x.StreamId
	}
	return ""
}
func (x *Event) GetVersion() int64 {
	if x != nil {
		return x.Version
	}
	return 0
}
func (x *Event) GetType() string {
	if x != nil {
		return x.Type
	}
	return ""
}
func (x *Event) GetPayloadJson() string {
	if x != nil {
		return x.PayloadJson
	}
	return ""
}
func (x *Event) GetRecordedAt() string {
	if x != nil {
		return x.RecordedAt
	}
	return ""
}

type ListRunsRequest struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *ListRunsRequest) Reset() {
	*x = ListRunsRequest{}
	mi := &file_engine_v1_engine_proto_msgTypes[1]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}
func (x *ListRunsRequest) String() string {
	return protoimpl.X.MessageStringOf(x)
}
func (*ListRunsRequest) ProtoMessage() {}
func (x *ListRunsRequest) ProtoReflect() protoreflect.Message {
	mi := &file_engine_v1_engine_proto_msgTypes[1]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}
func (*ListRunsRequest) Descriptor() ([]byte, []int) {
	return file_engine_v1_engine_proto_rawDescGZIP(), []int{1}
}

type RunSummary struct {
	state             protoimpl.MessageState `protogen:"open.v1"`
	RunId             string                 `protobuf:"bytes,1,opt,name=run_id,json=runId,proto3" json:"run_id,omitempty"`
	EngagementId      string                 `protobuf:"bytes,2,opt,name=engagement_id,json=engagementId,proto3" json:"engagement_id,omitempty"`
	Status            string                 `protobuf:"bytes,3,opt,name=status,proto3" json:"status,omitempty"`
	StopReason        string                 `protobuf:"bytes,4,opt,name=stop_reason,json=stopReason,proto3" json:"stop_reason,omitempty"`
	CreatedAt         string                 `protobuf:"bytes,5,opt,name=created_at,json=createdAt,proto3" json:"created_at,omitempty"`
	StoppedAt         string                 `protobuf:"bytes,6,opt,name=stopped_at,json=stoppedAt,proto3" json:"stopped_at,omitempty"`
	Allowlist         []string               `protobuf:"bytes,7,rep,name=allowlist,proto3" json:"allowlist,omitempty"`
	WindowStart       string                 `protobuf:"bytes,8,opt,name=window_start,json=windowStart,proto3" json:"window_start,omitempty"`
	WindowEnd         string                 `protobuf:"bytes,9,opt,name=window_end,json=windowEnd,proto3" json:"window_end,omitempty"`
	OwnershipVerified bool                   `protobuf:"varint,10,opt,name=ownership_verified,json=ownershipVerified,proto3" json:"ownership_verified,omitempty"`
	MaxSteps          int32                  `protobuf:"varint,11,opt,name=max_steps,json=maxSteps,proto3" json:"max_steps,omitempty"`
	MaxStepsPerMinute int32                  `protobuf:"varint,12,opt,name=max_steps_per_minute,json=maxStepsPerMinute,proto3" json:"max_steps_per_minute,omitempty"`
	ApprovedSteps     int32                  `protobuf:"varint,13,opt,name=approved_steps,json=approvedSteps,proto3" json:"approved_steps,omitempty"`
	RejectedSteps     int32                  `protobuf:"varint,14,opt,name=rejected_steps,json=rejectedSteps,proto3" json:"rejected_steps,omitempty"`
	CompletedSteps    int32                  `protobuf:"varint,15,opt,name=completed_steps,json=completedSteps,proto3" json:"completed_steps,omitempty"`
	ProposedSteps     int32                  `protobuf:"varint,16,opt,name=proposed_steps,json=proposedSteps,proto3" json:"proposed_steps,omitempty"`
	DetectedSteps     int32                  `protobuf:"varint,17,opt,name=detected_steps,json=detectedSteps,proto3" json:"detected_steps,omitempty"`
	MissedSteps       int32                  `protobuf:"varint,18,opt,name=missed_steps,json=missedSteps,proto3" json:"missed_steps,omitempty"`
	NoisySteps        int32                  `protobuf:"varint,19,opt,name=noisy_steps,json=noisySteps,proto3" json:"noisy_steps,omitempty"`
	unknownFields     protoimpl.UnknownFields
	sizeCache         protoimpl.SizeCache
}

func (x *RunSummary) Reset() {
	*x = RunSummary{}
	mi := &file_engine_v1_engine_proto_msgTypes[2]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}
func (x *RunSummary) String() string {
	return protoimpl.X.MessageStringOf(x)
}
func (*RunSummary) ProtoMessage() {}
func (x *RunSummary) ProtoReflect() protoreflect.Message {
	mi := &file_engine_v1_engine_proto_msgTypes[2]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}
func (*RunSummary) Descriptor() ([]byte, []int) {
	return file_engine_v1_engine_proto_rawDescGZIP(), []int{2}
}
func (x *RunSummary) GetRunId() string {
	if x != nil {
		return x.RunId
	}
	return ""
}
func (x *RunSummary) GetEngagementId() string {
	if x != nil {
		return x.EngagementId
	}
	return ""
}
func (x *RunSummary) GetStatus() string {
	if x != nil {
		return x.Status
	}
	return ""
}
func (x *RunSummary) GetStopReason() string {
	if x != nil {
		return x.StopReason
	}
	return ""
}
func (x *RunSummary) GetCreatedAt() string {
	if x != nil {
		return x.CreatedAt
	}
	return ""
}
func (x *RunSummary) GetStoppedAt() string {
	if x != nil {
		return x.StoppedAt
	}
	return ""
}
func (x *RunSummary) GetAllowlist() []string {
	if x != nil {
		return x.Allowlist
	}
	return nil
}
func (x *RunSummary) GetWindowStart() string {
	if x != nil {
		return x.WindowStart
	}
	return ""
}
func (x *RunSummary) GetWindowEnd() string {
	if x != nil {
		return x.WindowEnd
	}
	return ""
}
func (x *RunSummary) GetOwnershipVerified() bool {
	if x != nil {
		return x.OwnershipVerified
	}
	return false
}
func (x *RunSummary) GetMaxSteps() int32 {
	if x != nil {
		return x.MaxSteps
	}
	return 0
}
func (x *RunSummary) GetMaxStepsPerMinute() int32 {
	if x != nil {
		return x.MaxStepsPerMinute
	}
	return 0
}
func (x *RunSummary) GetApprovedSteps() int32 {
	if x != nil {
		return x.ApprovedSteps
	}
	return 0
}
func (x *RunSummary) GetRejectedSteps() int32 {
	if x != nil {
		return x.RejectedSteps
	}
	return 0
}
func (x *RunSummary) GetCompletedSteps() int32 {
	if x != nil {
		return x.CompletedSteps
	}
	return 0
}
func (x *RunSummary) GetProposedSteps() int32 {
	if x != nil {
		return x.ProposedSteps
	}
	return 0
}
func (x *RunSummary) GetDetectedSteps() int32 {
	if x != nil {
		return x.DetectedSteps
	}
	return 0
}
func (x *RunSummary) GetMissedSteps() int32 {
	if x != nil {
		return x.MissedSteps
	}
	return 0
}
func (x *RunSummary) GetNoisySteps() int32 {
	if x != nil {
		return x.NoisySteps
	}
	return 0
}

type ListRunsResponse struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	Runs          []*RunSummary          `protobuf:"bytes,1,rep,name=runs,proto3" json:"runs,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *ListRunsResponse) Reset() {
	*x = ListRunsResponse{}
	mi := &file_engine_v1_engine_proto_msgTypes[3]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}
func (x *ListRunsResponse) String() string {
	return protoimpl.X.MessageStringOf(x)
}
func (*ListRunsResponse) ProtoMessage() {}
func (x *ListRunsResponse) ProtoReflect() protoreflect.Message {
	mi := &file_engine_v1_engine_proto_msgTypes[3]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}
func (*ListRunsResponse) Descriptor() ([]byte, []int) {
	return file_engine_v1_engine_proto_rawDescGZIP(), []int{3}
}
func (x *ListRunsResponse) GetRuns() []*RunSummary {
	if x != nil {
		return x.Runs
	}
	return nil
}

type CreateRunRequest struct {
	state             protoimpl.MessageState `protogen:"open.v1"`
	EngagementId      string                 `protobuf:"bytes,1,opt,name=engagement_id,json=engagementId,proto3" json:"engagement_id,omitempty"`
	Allowlist         []string               `protobuf:"bytes,2,rep,name=allowlist,proto3" json:"allowlist,omitempty"`
	WindowStart       string                 `protobuf:"bytes,3,opt,name=window_start,json=windowStart,proto3" json:"window_start,omitempty"`
	WindowEnd         string                 `protobuf:"bytes,4,opt,name=window_end,json=windowEnd,proto3" json:"window_end,omitempty"`
	OwnershipVerified bool                   `protobuf:"varint,5,opt,name=ownership_verified,json=ownershipVerified,proto3" json:"ownership_verified,omitempty"`
	MaxSteps          int32                  `protobuf:"varint,6,opt,name=max_steps,json=maxSteps,proto3" json:"max_steps,omitempty"`
	MaxStepsPerMinute int32                  `protobuf:"varint,7,opt,name=max_steps_per_minute,json=maxStepsPerMinute,proto3" json:"max_steps_per_minute,omitempty"`
	unknownFields     protoimpl.UnknownFields
	sizeCache         protoimpl.SizeCache
}

func (x *CreateRunRequest) Reset() {
	*x = CreateRunRequest{}
	mi := &file_engine_v1_engine_proto_msgTypes[4]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}
func (x *CreateRunRequest) String() string {
	return protoimpl.X.MessageStringOf(x)
}
func (*CreateRunRequest) ProtoMessage() {}
func (x *CreateRunRequest) ProtoReflect() protoreflect.Message {
	mi := &file_engine_v1_engine_proto_msgTypes[4]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}
func (*CreateRunRequest) Descriptor() ([]byte, []int) {
	return file_engine_v1_engine_proto_rawDescGZIP(), []int{4}
}
func (x *CreateRunRequest) GetEngagementId() string {
	if x != nil {
		return x.EngagementId
	}
	return ""
}
func (x *CreateRunRequest) GetAllowlist() []string {
	if x != nil {
		return x.Allowlist
	}
	return nil
}
func (x *CreateRunRequest) GetWindowStart() string {
	if x != nil {
		return x.WindowStart
	}
	return ""
}
func (x *CreateRunRequest) GetWindowEnd() string {
	if x != nil {
		return x.WindowEnd
	}
	return ""
}
func (x *CreateRunRequest) GetOwnershipVerified() bool {
	if x != nil {
		return x.OwnershipVerified
	}
	return false
}
func (x *CreateRunRequest) GetMaxSteps() int32 {
	if x != nil {
		return x.MaxSteps
	}
	return 0
}
func (x *CreateRunRequest) GetMaxStepsPerMinute() int32 {
	if x != nil {
		return x.MaxStepsPerMinute
	}
	return 0
}

type CreateRunResponse struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	Run           *RunSummary            `protobuf:"bytes,1,opt,name=run,proto3" json:"run,omitempty"`
	MessageZh     string                 `protobuf:"bytes,2,opt,name=message_zh,json=messageZh,proto3" json:"message_zh,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *CreateRunResponse) Reset() {
	*x = CreateRunResponse{}
	mi := &file_engine_v1_engine_proto_msgTypes[5]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}
func (x *CreateRunResponse) String() string {
	return protoimpl.X.MessageStringOf(x)
}
func (*CreateRunResponse) ProtoMessage() {}
func (x *CreateRunResponse) ProtoReflect() protoreflect.Message {
	mi := &file_engine_v1_engine_proto_msgTypes[5]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}
func (*CreateRunResponse) Descriptor() ([]byte, []int) {
	return file_engine_v1_engine_proto_rawDescGZIP(), []int{5}
}
func (x *CreateRunResponse) GetRun() *RunSummary {
	if x != nil {
		return x.Run
	}
	return nil
}
func (x *CreateRunResponse) GetMessageZh() string {
	if x != nil {
		return x.MessageZh
	}
	return ""
}

type GetRunRequest struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	RunId         string                 `protobuf:"bytes,1,opt,name=run_id,json=runId,proto3" json:"run_id,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *GetRunRequest) Reset() {
	*x = GetRunRequest{}
	mi := &file_engine_v1_engine_proto_msgTypes[6]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}
func (x *GetRunRequest) String() string {
	return protoimpl.X.MessageStringOf(x)
}
func (*GetRunRequest) ProtoMessage() {}
func (x *GetRunRequest) ProtoReflect() protoreflect.Message {
	mi := &file_engine_v1_engine_proto_msgTypes[6]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}
func (*GetRunRequest) Descriptor() ([]byte, []int) {
	return file_engine_v1_engine_proto_rawDescGZIP(), []int{6}
}
func (x *GetRunRequest) GetRunId() string {
	if x != nil {
		return x.RunId
	}
	return ""
}

type GetRunResponse struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	Run           *RunSummary            `protobuf:"bytes,1,opt,name=run,proto3" json:"run,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *GetRunResponse) Reset() {
	*x = GetRunResponse{}
	mi := &file_engine_v1_engine_proto_msgTypes[7]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}
func (x *GetRunResponse) String() string {
	return protoimpl.X.MessageStringOf(x)
}
func (*GetRunResponse) ProtoMessage() {}
func (x *GetRunResponse) ProtoReflect() protoreflect.Message {
	mi := &file_engine_v1_engine_proto_msgTypes[7]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}
func (*GetRunResponse) Descriptor() ([]byte, []int) {
	return file_engine_v1_engine_proto_rawDescGZIP(), []int{7}
}
func (x *GetRunResponse) GetRun() *RunSummary {
	if x != nil {
		return x.Run
	}
	return nil
}

type ListStepsRequest struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	RunId         string                 `protobuf:"bytes,1,opt,name=run_id,json=runId,proto3" json:"run_id,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *ListStepsRequest) Reset() {
	*x = ListStepsRequest{}
	mi := &file_engine_v1_engine_proto_msgTypes[8]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}
func (x *ListStepsRequest) String() string {
	return protoimpl.X.MessageStringOf(x)
}
func (*ListStepsRequest) ProtoMessage() {}
func (x *ListStepsRequest) ProtoReflect() protoreflect.Message {
	mi := &file_engine_v1_engine_proto_msgTypes[8]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}
func (*ListStepsRequest) Descriptor() ([]byte, []int) {
	return file_engine_v1_engine_proto_rawDescGZIP(), []int{8}
}
func (x *ListStepsRequest) GetRunId() string {
	if x != nil {
		return x.RunId
	}
	return ""
}

type Step struct {
	state            protoimpl.MessageState `protogen:"open.v1"`
	StepId           string                 `protobuf:"bytes,1,opt,name=step_id,json=stepId,proto3" json:"step_id,omitempty"`
	RunId            string                 `protobuf:"bytes,2,opt,name=run_id,json=runId,proto3" json:"run_id,omitempty"`
	ProposalId       string                 `protobuf:"bytes,3,opt,name=proposal_id,json=proposalId,proto3" json:"proposal_id,omitempty"`
	Agent            string                 `protobuf:"bytes,4,opt,name=agent,proto3" json:"agent,omitempty"`
	Action           string                 `protobuf:"bytes,5,opt,name=action,proto3" json:"action,omitempty"`
	Target           string                 `protobuf:"bytes,6,opt,name=target,proto3" json:"target,omitempty"`
	Rationale        string                 `protobuf:"bytes,7,opt,name=rationale,proto3" json:"rationale,omitempty"`
	ExpectedSignals  []string               `protobuf:"bytes,8,rep,name=expected_signals,json=expectedSignals,proto3" json:"expected_signals,omitempty"`
	Status           string                 `protobuf:"bytes,9,opt,name=status,proto3" json:"status,omitempty"`
	ProposedAt       string                 `protobuf:"bytes,10,opt,name=proposed_at,json=proposedAt,proto3" json:"proposed_at,omitempty"`
	ApprovedAt       string                 `protobuf:"bytes,11,opt,name=approved_at,json=approvedAt,proto3" json:"approved_at,omitempty"`
	GateResult       string                 `protobuf:"bytes,12,opt,name=gate_result,json=gateResult,proto3" json:"gate_result,omitempty"`
	GateSummaryJson  string                 `protobuf:"bytes,13,opt,name=gate_summary_json,json=gateSummaryJson,proto3" json:"gate_summary_json,omitempty"`
	RejectedAt       string                 `protobuf:"bytes,14,opt,name=rejected_at,json=rejectedAt,proto3" json:"rejected_at,omitempty"`
	ReasonCode       string                 `protobuf:"bytes,15,opt,name=reason_code,json=reasonCode,proto3" json:"reason_code,omitempty"`
	ReasonZh         string                 `protobuf:"bytes,16,opt,name=reason_zh,json=reasonZh,proto3" json:"reason_zh,omitempty"`
	CompletedAt      string                 `protobuf:"bytes,17,opt,name=completed_at,json=completedAt,proto3" json:"completed_at,omitempty"`
	ReceiptStatus    string                 `protobuf:"bytes,18,opt,name=receipt_status,json=receiptStatus,proto3" json:"receipt_status,omitempty"`
	ReceiptElapsedMs int64                  `protobuf:"varint,19,opt,name=receipt_elapsed_ms,json=receiptElapsedMs,proto3" json:"receipt_elapsed_ms,omitempty"`
	ReceiptSimulated bool                   `protobuf:"varint,20,opt,name=receipt_simulated,json=receiptSimulated,proto3" json:"receipt_simulated,omitempty"`
	RevisesStepId    string                 `protobuf:"bytes,21,opt,name=revises_step_id,json=revisesStepId,proto3" json:"revises_step_id,omitempty"`
	Classification   string                 `protobuf:"bytes,22,opt,name=classification,proto3" json:"classification,omitempty"`
	AlertIds         []string               `protobuf:"bytes,23,rep,name=alert_ids,json=alertIds,proto3" json:"alert_ids,omitempty"`
	CorrelatedAt     string                 `protobuf:"bytes,24,opt,name=correlated_at,json=correlatedAt,proto3" json:"correlated_at,omitempty"`
	WindowStart      string                 `protobuf:"bytes,25,opt,name=window_start,json=windowStart,proto3" json:"window_start,omitempty"`
	WindowEnd        string                 `protobuf:"bytes,26,opt,name=window_end,json=windowEnd,proto3" json:"window_end,omitempty"`
	unknownFields    protoimpl.UnknownFields
	sizeCache        protoimpl.SizeCache
}

func (x *Step) Reset() {
	*x = Step{}
	mi := &file_engine_v1_engine_proto_msgTypes[9]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}
func (x *Step) String() string {
	return protoimpl.X.MessageStringOf(x)
}
func (*Step) ProtoMessage() {}
func (x *Step) ProtoReflect() protoreflect.Message {
	mi := &file_engine_v1_engine_proto_msgTypes[9]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}
func (*Step) Descriptor() ([]byte, []int) {
	return file_engine_v1_engine_proto_rawDescGZIP(), []int{9}
}
func (x *Step) GetStepId() string {
	if x != nil {
		return x.StepId
	}
	return ""
}
func (x *Step) GetRunId() string {
	if x != nil {
		return x.RunId
	}
	return ""
}
func (x *Step) GetProposalId() string {
	if x != nil {
		return x.ProposalId
	}
	return ""
}
func (x *Step) GetAgent() string {
	if x != nil {
		return x.Agent
	}
	return ""
}
func (x *Step) GetAction() string {
	if x != nil {
		return x.Action
	}
	return ""
}
func (x *Step) GetTarget() string {
	if x != nil {
		return x.Target
	}
	return ""
}
func (x *Step) GetRationale() string {
	if x != nil {
		return x.Rationale
	}
	return ""
}
func (x *Step) GetExpectedSignals() []string {
	if x != nil {
		return x.ExpectedSignals
	}
	return nil
}
func (x *Step) GetStatus() string {
	if x != nil {
		return x.Status
	}
	return ""
}
func (x *Step) GetProposedAt() string {
	if x != nil {
		return x.ProposedAt
	}
	return ""
}
func (x *Step) GetApprovedAt() string {
	if x != nil {
		return x.ApprovedAt
	}
	return ""
}
func (x *Step) GetGateResult() string {
	if x != nil {
		return x.GateResult
	}
	return ""
}
func (x *Step) GetGateSummaryJson() string {
	if x != nil {
		return x.GateSummaryJson
	}
	return ""
}
func (x *Step) GetRejectedAt() string {
	if x != nil {
		return x.RejectedAt
	}
	return ""
}
func (x *Step) GetReasonCode() string {
	if x != nil {
		return x.ReasonCode
	}
	return ""
}
func (x *Step) GetReasonZh() string {
	if x != nil {
		return x.ReasonZh
	}
	return ""
}
func (x *Step) GetCompletedAt() string {
	if x != nil {
		return x.CompletedAt
	}
	return ""
}
func (x *Step) GetReceiptStatus() string {
	if x != nil {
		return x.ReceiptStatus
	}
	return ""
}
func (x *Step) GetReceiptElapsedMs() int64 {
	if x != nil {
		return x.ReceiptElapsedMs
	}
	return 0
}
func (x *Step) GetReceiptSimulated() bool {
	if x != nil {
		return x.ReceiptSimulated
	}
	return false
}
func (x *Step) GetRevisesStepId() string {
	if x != nil {
		return x.RevisesStepId
	}
	return ""
}
func (x *Step) GetClassification() string {
	if x != nil {
		return x.Classification
	}
	return ""
}
func (x *Step) GetAlertIds() []string {
	if x != nil {
		return x.AlertIds
	}
	return nil
}
func (x *Step) GetCorrelatedAt() string {
	if x != nil {
		return x.CorrelatedAt
	}
	return ""
}
func (x *Step) GetWindowStart() string {
	if x != nil {
		return x.WindowStart
	}
	return ""
}
func (x *Step) GetWindowEnd() string {
	if x != nil {
		return x.WindowEnd
	}
	return ""
}

type ListStepsResponse struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	RunId         string                 `protobuf:"bytes,1,opt,name=run_id,json=runId,proto3" json:"run_id,omitempty"`
	RunStatus     string                 `protobuf:"bytes,2,opt,name=run_status,json=runStatus,proto3" json:"run_status,omitempty"`
	StopReason    string                 `protobuf:"bytes,3,opt,name=stop_reason,json=stopReason,proto3" json:"stop_reason,omitempty"`
	Steps         []*Step                `protobuf:"bytes,4,rep,name=steps,proto3" json:"steps,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *ListStepsResponse) Reset() {
	*x = ListStepsResponse{}
	mi := &file_engine_v1_engine_proto_msgTypes[10]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}
func (x *ListStepsResponse) String() string {
	return protoimpl.X.MessageStringOf(x)
}
func (*ListStepsResponse) ProtoMessage() {}
func (x *ListStepsResponse) ProtoReflect() protoreflect.Message {
	mi := &file_engine_v1_engine_proto_msgTypes[10]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}
func (*ListStepsResponse) Descriptor() ([]byte, []int) {
	return file_engine_v1_engine_proto_rawDescGZIP(), []int{10}
}
func (x *ListStepsResponse) GetRunId() string {
	if x != nil {
		return x.RunId
	}
	return ""
}
func (x *ListStepsResponse) GetRunStatus() string {
	if x != nil {
		return x.RunStatus
	}
	return ""
}
func (x *ListStepsResponse) GetStopReason() string {
	if x != nil {
		return x.StopReason
	}
	return ""
}
func (x *ListStepsResponse) GetSteps() []*Step {
	if x != nil {
		return x.Steps
	}
	return nil
}

type ApproveStepRequest struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	RunId         string                 `protobuf:"bytes,1,opt,name=run_id,json=runId,proto3" json:"run_id,omitempty"`
	StepId        string                 `protobuf:"bytes,2,opt,name=step_id,json=stepId,proto3" json:"step_id,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *ApproveStepRequest) Reset() {
	*x = ApproveStepRequest{}
	mi := &file_engine_v1_engine_proto_msgTypes[11]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}
func (x *ApproveStepRequest) String() string {
	return protoimpl.X.MessageStringOf(x)
}
func (*ApproveStepRequest) ProtoMessage() {}
func (x *ApproveStepRequest) ProtoReflect() protoreflect.Message {
	mi := &file_engine_v1_engine_proto_msgTypes[11]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}
func (*ApproveStepRequest) Descriptor() ([]byte, []int) {
	return file_engine_v1_engine_proto_rawDescGZIP(), []int{11}
}
func (x *ApproveStepRequest) GetRunId() string {
	if x != nil {
		return x.RunId
	}
	return ""
}
func (x *ApproveStepRequest) GetStepId() string {
	if x != nil {
		return x.StepId
	}
	return ""
}

type ApproveStepResponse struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	Step          *Step                  `protobuf:"bytes,1,opt,name=step,proto3" json:"step,omitempty"`
	MessageZh     string                 `protobuf:"bytes,2,opt,name=message_zh,json=messageZh,proto3" json:"message_zh,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *ApproveStepResponse) Reset() {
	*x = ApproveStepResponse{}
	mi := &file_engine_v1_engine_proto_msgTypes[12]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}
func (x *ApproveStepResponse) String() string {
	return protoimpl.X.MessageStringOf(x)
}
func (*ApproveStepResponse) ProtoMessage() {}
func (x *ApproveStepResponse) ProtoReflect() protoreflect.Message {
	mi := &file_engine_v1_engine_proto_msgTypes[12]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}
func (*ApproveStepResponse) Descriptor() ([]byte, []int) {
	return file_engine_v1_engine_proto_rawDescGZIP(), []int{12}
}
func (x *ApproveStepResponse) GetStep() *Step {
	if x != nil {
		return x.Step
	}
	return nil
}
func (x *ApproveStepResponse) GetMessageZh() string {
	if x != nil {
		return x.MessageZh
	}
	return ""
}

type PlanRunRequest struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	RunId         string                 `protobuf:"bytes,1,opt,name=run_id,json=runId,proto3" json:"run_id,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *PlanRunRequest) Reset() {
	*x = PlanRunRequest{}
	mi := &file_engine_v1_engine_proto_msgTypes[13]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}
func (x *PlanRunRequest) String() string {
	return protoimpl.X.MessageStringOf(x)
}
func (*PlanRunRequest) ProtoMessage() {}
func (x *PlanRunRequest) ProtoReflect() protoreflect.Message {
	mi := &file_engine_v1_engine_proto_msgTypes[13]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}
func (*PlanRunRequest) Descriptor() ([]byte, []int) {
	return file_engine_v1_engine_proto_rawDescGZIP(), []int{13}
}
func (x *PlanRunRequest) GetRunId() string {
	if x != nil {
		return x.RunId
	}
	return ""
}

type PlanRunResponse struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	Accepted      bool                   `protobuf:"varint,1,opt,name=accepted,proto3" json:"accepted,omitempty"`
	MessageZh     string                 `protobuf:"bytes,2,opt,name=message_zh,json=messageZh,proto3" json:"message_zh,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *PlanRunResponse) Reset() {
	*x = PlanRunResponse{}
	mi := &file_engine_v1_engine_proto_msgTypes[14]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}
func (x *PlanRunResponse) String() string {
	return protoimpl.X.MessageStringOf(x)
}
func (*PlanRunResponse) ProtoMessage() {}
func (x *PlanRunResponse) ProtoReflect() protoreflect.Message {
	mi := &file_engine_v1_engine_proto_msgTypes[14]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}
func (*PlanRunResponse) Descriptor() ([]byte, []int) {
	return file_engine_v1_engine_proto_rawDescGZIP(), []int{14}
}
func (x *PlanRunResponse) GetAccepted() bool {
	if x != nil {
		return x.Accepted
	}
	return false
}
func (x *PlanRunResponse) GetMessageZh() string {
	if x != nil {
		return x.MessageZh
	}
	return ""
}

type ImportTelemetryRequest struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	RunId         string                 `protobuf:"bytes,1,opt,name=run_id,json=runId,proto3" json:"run_id,omitempty"`
	AlertId       string                 `protobuf:"bytes,2,opt,name=alert_id,json=alertId,proto3" json:"alert_id,omitempty"`
	StepId        string                 `protobuf:"bytes,3,opt,name=step_id,json=stepId,proto3" json:"step_id,omitempty"`
	ObservedAt    string                 `protobuf:"bytes,4,opt,name=observed_at,json=observedAt,proto3" json:"observed_at,omitempty"`
	Source        string                 `protobuf:"bytes,5,opt,name=source,proto3" json:"source,omitempty"`
	Rule          string                 `protobuf:"bytes,6,opt,name=rule,proto3" json:"rule,omitempty"`
	Message       string                 `protobuf:"bytes,7,opt,name=message,proto3" json:"message,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *ImportTelemetryRequest) Reset() {
	*x = ImportTelemetryRequest{}
	mi := &file_engine_v1_engine_proto_msgTypes[15]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}
func (x *ImportTelemetryRequest) String() string {
	return protoimpl.X.MessageStringOf(x)
}
func (*ImportTelemetryRequest) ProtoMessage() {}
func (x *ImportTelemetryRequest) ProtoReflect() protoreflect.Message {
	mi := &file_engine_v1_engine_proto_msgTypes[15]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}
func (*ImportTelemetryRequest) Descriptor() ([]byte, []int) {
	return file_engine_v1_engine_proto_rawDescGZIP(), []int{15}
}
func (x *ImportTelemetryRequest) GetRunId() string {
	if x != nil {
		return x.RunId
	}
	return ""
}
func (x *ImportTelemetryRequest) GetAlertId() string {
	if x != nil {
		return x.AlertId
	}
	return ""
}
func (x *ImportTelemetryRequest) GetStepId() string {
	if x != nil {
		return x.StepId
	}
	return ""
}
func (x *ImportTelemetryRequest) GetObservedAt() string {
	if x != nil {
		return x.ObservedAt
	}
	return ""
}
func (x *ImportTelemetryRequest) GetSource() string {
	if x != nil {
		return x.Source
	}
	return ""
}
func (x *ImportTelemetryRequest) GetRule() string {
	if x != nil {
		return x.Rule
	}
	return ""
}
func (x *ImportTelemetryRequest) GetMessage() string {
	if x != nil {
		return x.Message
	}
	return ""
}

type ImportTelemetryResponse struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	AlertId       string                 `protobuf:"bytes,1,opt,name=alert_id,json=alertId,proto3" json:"alert_id,omitempty"`
	Duplicate     bool                   `protobuf:"varint,2,opt,name=duplicate,proto3" json:"duplicate,omitempty"`
	MessageZh     string                 `protobuf:"bytes,3,opt,name=message_zh,json=messageZh,proto3" json:"message_zh,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *ImportTelemetryResponse) Reset() {
	*x = ImportTelemetryResponse{}
	mi := &file_engine_v1_engine_proto_msgTypes[16]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}
func (x *ImportTelemetryResponse) String() string {
	return protoimpl.X.MessageStringOf(x)
}
func (*ImportTelemetryResponse) ProtoMessage() {}
func (x *ImportTelemetryResponse) ProtoReflect() protoreflect.Message {
	mi := &file_engine_v1_engine_proto_msgTypes[16]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}
func (*ImportTelemetryResponse) Descriptor() ([]byte, []int) {
	return file_engine_v1_engine_proto_rawDescGZIP(), []int{16}
}
func (x *ImportTelemetryResponse) GetAlertId() string {
	if x != nil {
		return x.AlertId
	}
	return ""
}
func (x *ImportTelemetryResponse) GetDuplicate() bool {
	if x != nil {
		return x.Duplicate
	}
	return false
}
func (x *ImportTelemetryResponse) GetMessageZh() string {
	if x != nil {
		return x.MessageZh
	}
	return ""
}

type TriggerKillSwitchRequest struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	RunId         string                 `protobuf:"bytes,1,opt,name=run_id,json=runId,proto3" json:"run_id,omitempty"`
	Confirmed     bool                   `protobuf:"varint,2,opt,name=confirmed,proto3" json:"confirmed,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *TriggerKillSwitchRequest) Reset() {
	*x = TriggerKillSwitchRequest{}
	mi := &file_engine_v1_engine_proto_msgTypes[17]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}
func (x *TriggerKillSwitchRequest) String() string {
	return protoimpl.X.MessageStringOf(x)
}
func (*TriggerKillSwitchRequest) ProtoMessage() {}
func (x *TriggerKillSwitchRequest) ProtoReflect() protoreflect.Message {
	mi := &file_engine_v1_engine_proto_msgTypes[17]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}
func (*TriggerKillSwitchRequest) Descriptor() ([]byte, []int) {
	return file_engine_v1_engine_proto_rawDescGZIP(), []int{17}
}
func (x *TriggerKillSwitchRequest) GetRunId() string {
	if x != nil {
		return x.RunId
	}
	return ""
}
func (x *TriggerKillSwitchRequest) GetConfirmed() bool {
	if x != nil {
		return x.Confirmed
	}
	return false
}

type TriggerKillSwitchResponse struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	Triggered     bool                   `protobuf:"varint,1,opt,name=triggered,proto3" json:"triggered,omitempty"`
	StoppedRuns   int32                  `protobuf:"varint,2,opt,name=stopped_runs,json=stoppedRuns,proto3" json:"stopped_runs,omitempty"`
	MessageZh     string                 `protobuf:"bytes,3,opt,name=message_zh,json=messageZh,proto3" json:"message_zh,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *TriggerKillSwitchResponse) Reset() {
	*x = TriggerKillSwitchResponse{}
	mi := &file_engine_v1_engine_proto_msgTypes[18]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}
func (x *TriggerKillSwitchResponse) String() string {
	return protoimpl.X.MessageStringOf(x)
}
func (*TriggerKillSwitchResponse) ProtoMessage() {}
func (x *TriggerKillSwitchResponse) ProtoReflect() protoreflect.Message {
	mi := &file_engine_v1_engine_proto_msgTypes[18]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}
func (*TriggerKillSwitchResponse) Descriptor() ([]byte, []int) {
	return file_engine_v1_engine_proto_rawDescGZIP(), []int{18}
}
func (x *TriggerKillSwitchResponse) GetTriggered() bool {
	if x != nil {
		return x.Triggered
	}
	return false
}
func (x *TriggerKillSwitchResponse) GetStoppedRuns() int32 {
	if x != nil {
		return x.StoppedRuns
	}
	return 0
}
func (x *TriggerKillSwitchResponse) GetMessageZh() string {
	if x != nil {
		return x.MessageZh
	}
	return ""
}

type StreamEventsRequest struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	RunId         string                 `protobuf:"bytes,1,opt,name=run_id,json=runId,proto3" json:"run_id,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *StreamEventsRequest) Reset() {
	*x = StreamEventsRequest{}
	mi := &file_engine_v1_engine_proto_msgTypes[19]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}
func (x *StreamEventsRequest) String() string {
	return protoimpl.X.MessageStringOf(x)
}
func (*StreamEventsRequest) ProtoMessage() {}
func (x *StreamEventsRequest) ProtoReflect() protoreflect.Message {
	mi := &file_engine_v1_engine_proto_msgTypes[19]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}
func (*StreamEventsRequest) Descriptor() ([]byte, []int) {
	return file_engine_v1_engine_proto_rawDescGZIP(), []int{19}
}
func (x *StreamEventsRequest) GetRunId() string {
	if x != nil {
		return x.RunId
	}
	return ""
}

type GetTimelineRequest struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	RunId         string                 `protobuf:"bytes,1,opt,name=run_id,json=runId,proto3" json:"run_id,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *GetTimelineRequest) Reset() {
	*x = GetTimelineRequest{}
	mi := &file_engine_v1_engine_proto_msgTypes[20]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}
func (x *GetTimelineRequest) String() string {
	return protoimpl.X.MessageStringOf(x)
}
func (*GetTimelineRequest) ProtoMessage() {}
func (x *GetTimelineRequest) ProtoReflect() protoreflect.Message {
	mi := &file_engine_v1_engine_proto_msgTypes[20]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}
func (*GetTimelineRequest) Descriptor() ([]byte, []int) {
	return file_engine_v1_engine_proto_rawDescGZIP(), []int{20}
}
func (x *GetTimelineRequest) GetRunId() string {
	if x != nil {
		return x.RunId
	}
	return ""
}

type GetTimelineResponse struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	RunId         string                 `protobuf:"bytes,1,opt,name=run_id,json=runId,proto3" json:"run_id,omitempty"`
	Json          string                 `protobuf:"bytes,2,opt,name=json,proto3" json:"json,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *GetTimelineResponse) Reset() {
	*x = GetTimelineResponse{}
	mi := &file_engine_v1_engine_proto_msgTypes[21]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}
func (x *GetTimelineResponse) String() string {
	return protoimpl.X.MessageStringOf(x)
}
func (*GetTimelineResponse) ProtoMessage() {}
func (x *GetTimelineResponse) ProtoReflect() protoreflect.Message {
	mi := &file_engine_v1_engine_proto_msgTypes[21]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}
func (*GetTimelineResponse) Descriptor() ([]byte, []int) {
	return file_engine_v1_engine_proto_rawDescGZIP(), []int{21}
}
func (x *GetTimelineResponse) GetRunId() string {
	if x != nil {
		return x.RunId
	}
	return ""
}
func (x *GetTimelineResponse) GetJson() string {
	if x != nil {
		return x.Json
	}
	return ""
}

type GetFindingsRequest struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	RunId         string                 `protobuf:"bytes,1,opt,name=run_id,json=runId,proto3" json:"run_id,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *GetFindingsRequest) Reset() {
	*x = GetFindingsRequest{}
	mi := &file_engine_v1_engine_proto_msgTypes[22]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}
func (x *GetFindingsRequest) String() string {
	return protoimpl.X.MessageStringOf(x)
}
func (*GetFindingsRequest) ProtoMessage() {}
func (x *GetFindingsRequest) ProtoReflect() protoreflect.Message {
	mi := &file_engine_v1_engine_proto_msgTypes[22]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}
func (*GetFindingsRequest) Descriptor() ([]byte, []int) {
	return file_engine_v1_engine_proto_rawDescGZIP(), []int{22}
}
func (x *GetFindingsRequest) GetRunId() string {
	if x != nil {
		return x.RunId
	}
	return ""
}

type GetFindingsResponse struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	RunId         string                 `protobuf:"bytes,1,opt,name=run_id,json=runId,proto3" json:"run_id,omitempty"`
	Json          string                 `protobuf:"bytes,2,opt,name=json,proto3" json:"json,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *GetFindingsResponse) Reset() {
	*x = GetFindingsResponse{}
	mi := &file_engine_v1_engine_proto_msgTypes[23]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}
func (x *GetFindingsResponse) String() string {
	return protoimpl.X.MessageStringOf(x)
}
func (*GetFindingsResponse) ProtoMessage() {}
func (x *GetFindingsResponse) ProtoReflect() protoreflect.Message {
	mi := &file_engine_v1_engine_proto_msgTypes[23]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}
func (*GetFindingsResponse) Descriptor() ([]byte, []int) {
	return file_engine_v1_engine_proto_rawDescGZIP(), []int{23}
}
func (x *GetFindingsResponse) GetRunId() string {
	if x != nil {
		return x.RunId
	}
	return ""
}
func (x *GetFindingsResponse) GetJson() string {
	if x != nil {
		return x.Json
	}
	return ""
}

type GetCoverageRequest struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	RunId         string                 `protobuf:"bytes,1,opt,name=run_id,json=runId,proto3" json:"run_id,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *GetCoverageRequest) Reset() {
	*x = GetCoverageRequest{}
	mi := &file_engine_v1_engine_proto_msgTypes[24]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}
func (x *GetCoverageRequest) String() string {
	return protoimpl.X.MessageStringOf(x)
}
func (*GetCoverageRequest) ProtoMessage() {}
func (x *GetCoverageRequest) ProtoReflect() protoreflect.Message {
	mi := &file_engine_v1_engine_proto_msgTypes[24]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}
func (*GetCoverageRequest) Descriptor() ([]byte, []int) {
	return file_engine_v1_engine_proto_rawDescGZIP(), []int{24}
}
func (x *GetCoverageRequest) GetRunId() string {
	if x != nil {
		return x.RunId
	}
	return ""
}

type GetCoverageResponse struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	RunId         string                 `protobuf:"bytes,1,opt,name=run_id,json=runId,proto3" json:"run_id,omitempty"`
	Json          string                 `protobuf:"bytes,2,opt,name=json,proto3" json:"json,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *GetCoverageResponse) Reset() {
	*x = GetCoverageResponse{}
	mi := &file_engine_v1_engine_proto_msgTypes[25]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}
func (x *GetCoverageResponse) String() string {
	return protoimpl.X.MessageStringOf(x)
}
func (*GetCoverageResponse) ProtoMessage() {}
func (x *GetCoverageResponse) ProtoReflect() protoreflect.Message {
	mi := &file_engine_v1_engine_proto_msgTypes[25]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}
func (*GetCoverageResponse) Descriptor() ([]byte, []int) {
	return file_engine_v1_engine_proto_rawDescGZIP(), []int{25}
}
func (x *GetCoverageResponse) GetRunId() string {
	if x != nil {
		return x.RunId
	}
	return ""
}
func (x *GetCoverageResponse) GetJson() string {
	if x != nil {
		return x.Json
	}
	return ""
}

type GetStatusRequest struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *GetStatusRequest) Reset() {
	*x = GetStatusRequest{}
	mi := &file_engine_v1_engine_proto_msgTypes[26]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}
func (x *GetStatusRequest) String() string {
	return protoimpl.X.MessageStringOf(x)
}
func (*GetStatusRequest) ProtoMessage() {}
func (x *GetStatusRequest) ProtoReflect() protoreflect.Message {
	mi := &file_engine_v1_engine_proto_msgTypes[26]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}
func (*GetStatusRequest) Descriptor() ([]byte, []int) {
	return file_engine_v1_engine_proto_rawDescGZIP(), []int{26}
}

type GetStatusResponse struct {
	state            protoimpl.MessageState `protogen:"open.v1"`
	KillSwitchActive bool                   `protobuf:"varint,1,opt,name=kill_switch_active,json=killSwitchActive,proto3" json:"kill_switch_active,omitempty"`
	ActiveRuns       int32                  `protobuf:"varint,2,opt,name=active_runs,json=activeRuns,proto3" json:"active_runs,omitempty"`
	StatusZh         string                 `protobuf:"bytes,3,opt,name=status_zh,json=statusZh,proto3" json:"status_zh,omitempty"`
	Version          string                 `protobuf:"bytes,4,opt,name=version,proto3" json:"version,omitempty"`
	unknownFields    protoimpl.UnknownFields
	sizeCache        protoimpl.SizeCache
}

func (x *GetStatusResponse) Reset() {
	*x = GetStatusResponse{}
	mi := &file_engine_v1_engine_proto_msgTypes[27]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}
func (x *GetStatusResponse) String() string {
	return protoimpl.X.MessageStringOf(x)
}
func (*GetStatusResponse) ProtoMessage() {}
func (x *GetStatusResponse) ProtoReflect() protoreflect.Message {
	mi := &file_engine_v1_engine_proto_msgTypes[27]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}
func (*GetStatusResponse) Descriptor() ([]byte, []int) {
	return file_engine_v1_engine_proto_rawDescGZIP(), []int{27}
}
func (x *GetStatusResponse) GetKillSwitchActive() bool {
	if x != nil {
		return x.KillSwitchActive
	}
	return false
}
func (x *GetStatusResponse) GetActiveRuns() int32 {
	if x != nil {
		return x.ActiveRuns
	}
	return 0
}
func (x *GetStatusResponse) GetStatusZh() string {
	if x != nil {
		return x.StatusZh
	}
	return ""
}
func (x *GetStatusResponse) GetVersion() string {
	if x != nil {
		return x.Version
	}
	return ""
}

var File_engine_v1_engine_proto protoreflect.FileDescriptor

const file_engine_v1_engine_proto_rawDesc = "" +
	"\n" +
	"\x16engine/v1/engine.proto\x12\tengine.v1\"\xa6\x01\n" +
	"\x05Event\x12\x0e\n" +
	"\x02id\x18\x01 \x01(\tR\x02id\x12\x1b\n" +
	"\tstream_id\x18\x02 \x01(\tR\bstreamId\x12\x18\n" +
	"\aversion\x18\x03 \x01(\x03R\aversion\x12\x12\n" +
	"\x04type\x18\x04 \x01(\tR\x04type\x12!\n" +
	"\fpayload_json\x18\x05 \x01(\tR\vpayloadJson\x12\x1f\n" +
	"\vrecorded_at\x18\x06 \x01(\tR\n" +
	"recordedAt\"\x11\n" +
	"\x0fListRunsRequest\"\xa5\x05\n" +
	"\n" +
	"RunSummary\x12\x15\n" +
	"\x06run_id\x18\x01 \x01(\tR\x05runId\x12#\n" +
	"\rengagement_id\x18\x02 \x01(\tR\fengagementId\x12\x16\n" +
	"\x06status\x18\x03 \x01(\tR\x06status\x12\x1f\n" +
	"\vstop_reason\x18\x04 \x01(\tR\n" +
	"stopReason\x12\x1d\n" +
	"\n" +
	"created_at\x18\x05 \x01(\tR\tcreatedAt\x12\x1d\n" +
	"\n" +
	"stopped_at\x18\x06 \x01(\tR\tstoppedAt\x12\x1c\n" +
	"\tallowlist\x18\a \x03(\tR\tallowlist\x12!\n" +
	"\fwindow_start\x18\b \x01(\tR\vwindowStart\x12\x1d\n" +
	"\n" +
	"window_end\x18\t \x01(\tR\twindowEnd\x12-\n" +
	"\x12ownership_verified\x18\n" +
	" \x01(\bR\x11ownershipVerified\x12\x1b\n" +
	"\tmax_steps\x18\v \x01(\x05R\bmaxSteps\x12/\n" +
	"\x14max_steps_per_minute\x18\f \x01(\x05R\x11maxStepsPerMinute\x12%\n" +
	"\x0eapproved_steps\x18\r \x01(\x05R\rapprovedSteps\x12%\n" +
	"\x0erejected_steps\x18\x0e \x01(\x05R\rrejectedSteps\x12'\n" +
	"\x0fcompleted_steps\x18\x0f \x01(\x05R\x0ecompletedSteps\x12%\n" +
	"\x0eproposed_steps\x18\x10 \x01(\x05R\rproposedSteps\x12%\n" +
	"\x0edetected_steps\x18\x11 \x01(\x05R\rdetectedSteps\x12!\n" +
	"\fmissed_steps\x18\x12 \x01(\x05R\vmissedSteps\x12\x1f\n" +
	"\vnoisy_steps\x18\x13 \x01(\x05R\n" +
	"noisySteps\"=\n" +
	"\x10ListRunsResponse\x12)\n" +
	"\x04runs\x18\x01 \x03(\v2\x15.engine.v1.RunSummaryR\x04runs\"\x94\x02\n" +
	"\x10CreateRunRequest\x12#\n" +
	"\rengagement_id\x18\x01 \x01(\tR\fengagementId\x12\x1c\n" +
	"\tallowlist\x18\x02 \x03(\tR\tallowlist\x12!\n" +
	"\fwindow_start\x18\x03 \x01(\tR\vwindowStart\x12\x1d\n" +
	"\n" +
	"window_end\x18\x04 \x01(\tR\twindowEnd\x12-\n" +
	"\x12ownership_verified\x18\x05 \x01(\bR\x11ownershipVerified\x12\x1b\n" +
	"\tmax_steps\x18\x06 \x01(\x05R\bmaxSteps\x12/\n" +
	"\x14max_steps_per_minute\x18\a \x01(\x05R\x11maxStepsPerMinute\"[\n" +
	"\x11CreateRunResponse\x12'\n" +
	"\x03run\x18\x01 \x01(\v2\x15.engine.v1.RunSummaryR\x03run\x12\x1d\n" +
	"\n" +
	"message_zh\x18\x02 \x01(\tR\tmessageZh\"&\n" +
	"\rGetRunRequest\x12\x15\n" +
	"\x06run_id\x18\x01 \x01(\tR\x05runId\"9\n" +
	"\x0eGetRunResponse\x12'\n" +
	"\x03run\x18\x01 \x01(\v2\x15.engine.v1.RunSummaryR\x03run\")\n" +
	"\x10ListStepsRequest\x12\x15\n" +
	"\x06run_id\x18\x01 \x01(\tR\x05runId\"\xe5\x06\n" +
	"\x04Step\x12\x17\n" +
	"\astep_id\x18\x01 \x01(\tR\x06stepId\x12\x15\n" +
	"\x06run_id\x18\x02 \x01(\tR\x05runId\x12\x1f\n" +
	"\vproposal_id\x18\x03 \x01(\tR\n" +
	"proposalId\x12\x14\n" +
	"\x05agent\x18\x04 \x01(\tR\x05agent\x12\x16\n" +
	"\x06action\x18\x05 \x01(\tR\x06action\x12\x16\n" +
	"\x06target\x18\x06 \x01(\tR\x06target\x12\x1c\n" +
	"\trationale\x18\a \x01(\tR\trationale\x12)\n" +
	"\x10expected_signals\x18\b \x03(\tR\x0fexpectedSignals\x12\x16\n" +
	"\x06status\x18\t \x01(\tR\x06status\x12\x1f\n" +
	"\vproposed_at\x18\n" +
	" \x01(\tR\n" +
	"proposedAt\x12\x1f\n" +
	"\vapproved_at\x18\v \x01(\tR\n" +
	"approvedAt\x12\x1f\n" +
	"\vgate_result\x18\f \x01(\tR\n" +
	"gateResult\x12*\n" +
	"\x11gate_summary_json\x18\r \x01(\tR\x0fgateSummaryJson\x12\x1f\n" +
	"\vrejected_at\x18\x0e \x01(\tR\n" +
	"rejectedAt\x12\x1f\n" +
	"\vreason_code\x18\x0f \x01(\tR\n" +
	"reasonCode\x12\x1b\n" +
	"\treason_zh\x18\x10 \x01(\tR\breasonZh\x12!\n" +
	"\fcompleted_at\x18\x11 \x01(\tR\vcompletedAt\x12%\n" +
	"\x0ereceipt_status\x18\x12 \x01(\tR\rreceiptStatus\x12,\n" +
	"\x12receipt_elapsed_ms\x18\x13 \x01(\x03R\x10receiptElapsedMs\x12+\n" +
	"\x11receipt_simulated\x18\x14 \x01(\bR\x10receiptSimulated\x12&\n" +
	"\x0frevises_step_id\x18\x15 \x01(\tR\rrevisesStepId\x12&\n" +
	"\x0eclassification\x18\x16 \x01(\tR\x0eclassification\x12\x1b\n" +
	"\talert_ids\x18\x17 \x03(\tR\balertIds\x12#\n" +
	"\rcorrelated_at\x18\x18 \x01(\tR\fcorrelatedAt\x12!\n" +
	"\fwindow_start\x18\x19 \x01(\tR\vwindowStart\x12\x1d\n" +
	"\n" +
	"window_end\x18\x1a \x01(\tR\twindowEnd\"\x91\x01\n" +
	"\x11ListStepsResponse\x12\x15\n" +
	"\x06run_id\x18\x01 \x01(\tR\x05runId\x12\x1d\n" +
	"\n" +
	"run_status\x18\x02 \x01(\tR\trunStatus\x12\x1f\n" +
	"\vstop_reason\x18\x03 \x01(\tR\n" +
	"stopReason\x12%\n" +
	"\x05steps\x18\x04 \x03(\v2\x0f.engine.v1.StepR\x05steps\"D\n" +
	"\x12ApproveStepRequest\x12\x15\n" +
	"\x06run_id\x18\x01 \x01(\tR\x05runId\x12\x17\n" +
	"\astep_id\x18\x02 \x01(\tR\x06stepId\"Y\n" +
	"\x13ApproveStepResponse\x12#\n" +
	"\x04step\x18\x01 \x01(\v2\x0f.engine.v1.StepR\x04step\x12\x1d\n" +
	"\n" +
	"message_zh\x18\x02 \x01(\tR\tmessageZh\"'\n" +
	"\x0ePlanRunRequest\x12\x15\n" +
	"\x06run_id\x18\x01 \x01(\tR\x05runId\"L\n" +
	"\x0fPlanRunResponse\x12\x1a\n" +
	"\baccepted\x18\x01 \x01(\bR\baccepted\x12\x1d\n" +
	"\n" +
	"message_zh\x18\x02 \x01(\tR\tmessageZh\"\xca\x01\n" +
	"\x16ImportTelemetryRequest\x12\x15\n" +
	"\x06run_id\x18\x01 \x01(\tR\x05runId\x12\x19\n" +
	"\balert_id\x18\x02 \x01(\tR\aalertId\x12\x17\n" +
	"\astep_id\x18\x03 \x01(\tR\x06stepId\x12\x1f\n" +
	"\vobserved_at\x18\x04 \x01(\tR\n" +
	"observedAt\x12\x16\n" +
	"\x06source\x18\x05 \x01(\tR\x06source\x12\x12\n" +
	"\x04rule\x18\x06 \x01(\tR\x04rule\x12\x18\n" +
	"\amessage\x18\a \x01(\tR\amessage\"q\n" +
	"\x17ImportTelemetryResponse\x12\x19\n" +
	"\balert_id\x18\x01 \x01(\tR\aalertId\x12\x1c\n" +
	"\tduplicate\x18\x02 \x01(\bR\tduplicate\x12\x1d\n" +
	"\n" +
	"message_zh\x18\x03 \x01(\tR\tmessageZh\"O\n" +
	"\x18TriggerKillSwitchRequest\x12\x15\n" +
	"\x06run_id\x18\x01 \x01(\tR\x05runId\x12\x1c\n" +
	"\tconfirmed\x18\x02 \x01(\bR\tconfirmed\"{\n" +
	"\x19TriggerKillSwitchResponse\x12\x1c\n" +
	"\ttriggered\x18\x01 \x01(\bR\ttriggered\x12!\n" +
	"\fstopped_runs\x18\x02 \x01(\x05R\vstoppedRuns\x12\x1d\n" +
	"\n" +
	"message_zh\x18\x03 \x01(\tR\tmessageZh\",\n" +
	"\x13StreamEventsRequest\x12\x15\n" +
	"\x06run_id\x18\x01 \x01(\tR\x05runId\"+\n" +
	"\x12GetTimelineRequest\x12\x15\n" +
	"\x06run_id\x18\x01 \x01(\tR\x05runId\"@\n" +
	"\x13GetTimelineResponse\x12\x15\n" +
	"\x06run_id\x18\x01 \x01(\tR\x05runId\x12\x12\n" +
	"\x04json\x18\x02 \x01(\tR\x04json\"+\n" +
	"\x12GetFindingsRequest\x12\x15\n" +
	"\x06run_id\x18\x01 \x01(\tR\x05runId\"@\n" +
	"\x13GetFindingsResponse\x12\x15\n" +
	"\x06run_id\x18\x01 \x01(\tR\x05runId\x12\x12\n" +
	"\x04json\x18\x02 \x01(\tR\x04json\"+\n" +
	"\x12GetCoverageRequest\x12\x15\n" +
	"\x06run_id\x18\x01 \x01(\tR\x05runId\"@\n" +
	"\x13GetCoverageResponse\x12\x15\n" +
	"\x06run_id\x18\x01 \x01(\tR\x05runId\x12\x12\n" +
	"\x04json\x18\x02 \x01(\tR\x04json\"\x12\n" +
	"\x10GetStatusRequest\"\x99\x01\n" +
	"\x11GetStatusResponse\x12,\n" +
	"\x12kill_switch_active\x18\x01 \x01(\bR\x10killSwitchActive\x12\x1f\n" +
	"\vactive_runs\x18\x02 \x01(\x05R\n" +
	"activeRuns\x12\x1b\n" +
	"\tstatus_zh\x18\x03 \x01(\tR\bstatusZh\x12\x18\n" +
	"\aversion\x18\x04 \x01(\tR\aversion2\xdc\a\n" +
	"\x06Engine\x12C\n" +
	"\bListRuns\x12\x1a.engine.v1.ListRunsRequest\x1a\x1b.engine.v1.ListRunsResponse\x12F\n" +
	"\tCreateRun\x12\x1b.engine.v1.CreateRunRequest\x1a\x1c.engine.v1.CreateRunResponse\x12=\n" +
	"\x06GetRun\x12\x18.engine.v1.GetRunRequest\x1a\x19.engine.v1.GetRunResponse\x12F\n" +
	"\tListSteps\x12\x1b.engine.v1.ListStepsRequest\x1a\x1c.engine.v1.ListStepsResponse\x12L\n" +
	"\vApproveStep\x12\x1d.engine.v1.ApproveStepRequest\x1a\x1e.engine.v1.ApproveStepResponse\x12@\n" +
	"\aPlanRun\x12\x19.engine.v1.PlanRunRequest\x1a\x1a.engine.v1.PlanRunResponse\x12X\n" +
	"\x0fImportTelemetry\x12!.engine.v1.ImportTelemetryRequest\x1a\".engine.v1.ImportTelemetryResponse\x12^\n" +
	"\x11TriggerKillSwitch\x12#.engine.v1.TriggerKillSwitchRequest\x1a$.engine.v1.TriggerKillSwitchResponse\x12B\n" +
	"\fStreamEvents\x12\x1e.engine.v1.StreamEventsRequest\x1a\x10.engine.v1.Event0\x01\x12L\n" +
	"\vGetTimeline\x12\x1d.engine.v1.GetTimelineRequest\x1a\x1e.engine.v1.GetTimelineResponse\x12L\n" +
	"\vGetFindings\x12\x1d.engine.v1.GetFindingsRequest\x1a\x1e.engine.v1.GetFindingsResponse\x12L\n" +
	"\vGetCoverage\x12\x1d.engine.v1.GetCoverageRequest\x1a\x1e.engine.v1.GetCoverageResponse\x12F\n" +
	"\tGetStatus\x12\x1b.engine.v1.GetStatusRequest\x1a\x1c.engine.v1.GetStatusResponseB1Z/nezha_cyber_offsec/internal/grpcapi/pb;enginev1b\x06proto3"

var (
	file_engine_v1_engine_proto_rawDescOnce sync.Once
	file_engine_v1_engine_proto_rawDescData []byte
)

func file_engine_v1_engine_proto_rawDescGZIP() []byte {
	file_engine_v1_engine_proto_rawDescOnce.Do(func() {
		file_engine_v1_engine_proto_rawDescData = protoimpl.X.CompressGZIP(unsafe.Slice(unsafe.StringData(file_engine_v1_engine_proto_rawDesc), len(file_engine_v1_engine_proto_rawDesc)))
	})
	return file_engine_v1_engine_proto_rawDescData
}

var file_engine_v1_engine_proto_msgTypes = make([]protoimpl.MessageInfo, 28)
var file_engine_v1_engine_proto_goTypes = []any{
	(*Event)(nil),
	(*ListRunsRequest)(nil),
	(*RunSummary)(nil),
	(*ListRunsResponse)(nil),
	(*CreateRunRequest)(nil),
	(*CreateRunResponse)(nil),
	(*GetRunRequest)(nil),
	(*GetRunResponse)(nil),
	(*ListStepsRequest)(nil),
	(*Step)(nil),
	(*ListStepsResponse)(nil),
	(*ApproveStepRequest)(nil),
	(*ApproveStepResponse)(nil),
	(*PlanRunRequest)(nil),
	(*PlanRunResponse)(nil),
	(*ImportTelemetryRequest)(nil),
	(*ImportTelemetryResponse)(nil),
	(*TriggerKillSwitchRequest)(nil),
	(*TriggerKillSwitchResponse)(nil),
	(*StreamEventsRequest)(nil),
	(*GetTimelineRequest)(nil),
	(*GetTimelineResponse)(nil),
	(*GetFindingsRequest)(nil),
	(*GetFindingsResponse)(nil),
	(*GetCoverageRequest)(nil),
	(*GetCoverageResponse)(nil),
	(*GetStatusRequest)(nil),
	(*GetStatusResponse)(nil),
}
var file_engine_v1_engine_proto_depIdxs = []int32{
	2,
	2,
	2,
	9,
	9,
	1,
	4,
	6,
	8,
	11,
	13,
	15,
	17,
	19,
	20,
	22,
	24,
	26,
	3,
	5,
	7,
	10,
	12,
	14,
	16,
	18,
	0,
	21,
	23,
	25,
	27,
	18,
	5,
	5,
	5,
	0,
}

func init() { file_engine_v1_engine_proto_init() }
func file_engine_v1_engine_proto_init() {
	if File_engine_v1_engine_proto != nil {
		return
	}
	type x struct{}
	out := protoimpl.TypeBuilder{
		File: protoimpl.DescBuilder{
			GoPackagePath: reflect.TypeOf(x{}).PkgPath(),
			RawDescriptor: unsafe.Slice(unsafe.StringData(file_engine_v1_engine_proto_rawDesc), len(file_engine_v1_engine_proto_rawDesc)),
			NumEnums:      0,
			NumMessages:   28,
			NumExtensions: 0,
			NumServices:   1,
		},
		GoTypes:           file_engine_v1_engine_proto_goTypes,
		DependencyIndexes: file_engine_v1_engine_proto_depIdxs,
		MessageInfos:      file_engine_v1_engine_proto_msgTypes,
	}.Build()
	File_engine_v1_engine_proto = out.File
	file_engine_v1_engine_proto_goTypes = nil
	file_engine_v1_engine_proto_depIdxs = nil
}
