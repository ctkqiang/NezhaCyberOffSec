package eventstore

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
)

type MemoryStore struct {
	mu      sync.RWMutex
	streams map[string][]Event
	all     []Event
	ids     map[string]struct{}
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		streams: make(map[string][]Event),
		ids:     make(map[string]struct{}),
	}
}

func cloneEvent(ev Event) Event {
	payload := make(json.RawMessage, len(ev.Payload))
	copy(payload, ev.Payload)
	ev.Payload = payload
	return ev
}

func (s *MemoryStore) Append(ctx context.Context, streamID string, expectedVersion int64, events []Event) ([]Event, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := validateBatch(streamID, expectedVersion, events); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	existing := s.streams[streamID]
	if int64(len(existing)) != expectedVersion {
		return nil, &VersionConflictError{StreamID: streamID, Expected: expectedVersion, Actual: int64(len(existing))}
	}
	for _, ev := range events {
		if _, exists := s.ids[ev.ID]; exists {
			return nil, fmt.Errorf("事件标识已存在：%s", ev.ID)
		}
	}
	out := make([]Event, 0, len(events))
	for i, ev := range events {
		stored := cloneEvent(ev)
		stored.StreamID = streamID
		stored.Version = expectedVersion + int64(i) + 1
		stored.RecordedAt = stored.RecordedAt.UTC()
		s.streams[streamID] = append(s.streams[streamID], stored)
		s.all = append(s.all, stored)
		s.ids[stored.ID] = struct{}{}
		out = append(out, cloneEvent(stored))
	}
	return out, nil
}

func (s *MemoryStore) Load(ctx context.Context, streamID string) ([]Event, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	events := s.streams[streamID]
	out := make([]Event, 0, len(events))
	for _, ev := range events {
		out = append(out, cloneEvent(ev))
	}
	return out, nil
}

func (s *MemoryStore) LoadAll(ctx context.Context) ([]Event, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Event, 0, len(s.all))
	for _, ev := range s.all {
		out = append(out, cloneEvent(ev))
	}
	return out, nil
}

func (s *MemoryStore) StreamIDs(ctx context.Context, prefix string) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	ids := make([]string, 0)
	for streamID := range s.streams {
		if strings.HasPrefix(streamID, prefix) {
			ids = append(ids, streamID)
		}
	}
	sort.Strings(ids)
	return ids, nil
}

func (s *MemoryStore) Close() error {
	return nil
}
