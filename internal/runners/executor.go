package runners

import "context"

type ApprovedStep struct {
	RunID  string
	StepID string
	Action string
	Target string
	Method string
	Path   string
	Body   []byte
}

type Receipt struct {
	Status    string
	ElapsedMS int64
	Simulated bool
}

type Executor interface {
	Execute(ctx context.Context, step ApprovedStep) (Receipt, error)
}
