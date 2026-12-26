package domain

import (
	"fmt"

	"nezha_cyber_offsec/internal/eventstore"
)

type Engagement struct {
	ID    string
	Scope ScopeSnapshot
}

func NewEngagement() *Engagement {
	return &Engagement{}
}

func (e *Engagement) Apply(ev eventstore.Event) error {
	switch ev.Type {
	case EventEngagementScopeVerified:
		payload, err := unmarshalPayload[EngagementScopeVerified](ev)
		if err != nil {
			return err
		}
		e.ID = payload.EngagementID
		e.Scope = ScopeSnapshot{
			EngagementID:      payload.EngagementID,
			Allowlist:         append([]string(nil), payload.Allowlist...),
			Window:            Window{Start: toUTC(payload.Window.Start), End: toUTC(payload.Window.End)},
			OwnershipVerified: payload.OwnershipVerified,
			MaxSteps:          payload.MaxSteps,
			MaxStepsPerMinute: payload.MaxStepsPerMinute,
			VerifiedAt:        toUTC(payload.VerifiedAt),
		}
	default:
		return fmt.Errorf("未知事件类型：%s", ev.Type)
	}
	return nil
}

func HydrateEngagement(events []eventstore.Event) (*Engagement, error) {
	eng := NewEngagement()
	for _, ev := range events {
		if err := eng.Apply(ev); err != nil {
			return nil, err
		}
	}
	return eng, nil
}
