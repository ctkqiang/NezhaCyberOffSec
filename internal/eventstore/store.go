package eventstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

type Store interface {
	Append(ctx context.Context, streamID string, expectedVersion int64, events []Event) ([]Event, error)
	Load(ctx context.Context, streamID string) ([]Event, error)
	LoadAll(ctx context.Context) ([]Event, error)
	StreamIDs(ctx context.Context, prefix string) ([]string, error)
	Close() error
}

func validateBatch(streamID string, expectedVersion int64, events []Event) error {
	if streamID == "" {
		return errors.New("事件流标识不能为空")
	}
	if expectedVersion < 0 {
		return errors.New("期望版本不能为负数")
	}
	if len(events) == 0 {
		return errors.New("追加的事件不能为空")
	}
	seen := make(map[string]struct{}, len(events))
	for i := range events {
		ev := events[i]
		if ev.ID == "" {
			return fmt.Errorf("第 %d 个事件缺少唯一标识", i+1)
		}
		if _, exists := seen[ev.ID]; exists {
			return fmt.Errorf("批次内事件标识重复：%s", ev.ID)
		}
		seen[ev.ID] = struct{}{}
		if ev.Type == "" {
			return fmt.Errorf("事件 %s 缺少类型", ev.ID)
		}
		if len(ev.Payload) == 0 || !json.Valid(ev.Payload) {
			return fmt.Errorf("事件 %s 的载荷不是合法 JSON", ev.ID)
		}
		if ev.RecordedAt.IsZero() {
			return fmt.Errorf("事件 %s 缺少记录时间", ev.ID)
		}
	}
	return nil
}
