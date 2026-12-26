package eventstore

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type storeCase struct {
	name  string
	build func(t *testing.T) Store
}

func testStores(t *testing.T) []storeCase {
	t.Helper()
	return []storeCase{
		{
			name: "memory",
			build: func(t *testing.T) Store {
				t.Helper()
				return NewMemoryStore()
			},
		},
		{
			name: "sqlite",
			build: func(t *testing.T) Store {
				t.Helper()
				store, err := OpenSQLite(filepath.Join(t.TempDir(), "events.db"))
				if err != nil {
					t.Fatalf("打开 SQLite 失败：%v", err)
				}
				t.Cleanup(func() {
					_ = store.Close()
				})
				return store
			},
		},
	}
}

func sampleEvent(id, eventType string, recordedAt time.Time) Event {
	return Event{
		ID:         id,
		Type:       eventType,
		Payload:    json.RawMessage(`{"ok":true}`),
		RecordedAt: recordedAt,
	}
}

func eachStore(t *testing.T, fn func(t *testing.T, store Store)) {
	t.Helper()
	for _, tc := range testStores(t) {
		t.Run(tc.name, func(t *testing.T) {
			fn(t, tc.build(t))
		})
	}
}

func TestAppendAssignsVersionsAndLoadOrders(t *testing.T) {
	eachStore(t, func(t *testing.T, store Store) {
		ctx := context.Background()
		base := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
		saved, err := store.Append(ctx, "run:a", 0, []Event{
			sampleEvent("e1", "run.created", base),
			sampleEvent("e2", "step.proposed", base.Add(time.Second)),
		})
		if err != nil {
			t.Fatalf("追加事件失败：%v", err)
		}
		if len(saved) != 2 {
			t.Fatalf("期望返回 2 条事件，实际 %d", len(saved))
		}
		if saved[0].Version != 1 || saved[1].Version != 2 {
			t.Fatalf("版本分配错误：%d, %d", saved[0].Version, saved[1].Version)
		}
		if saved[0].StreamID != "run:a" || saved[1].StreamID != "run:a" {
			t.Fatalf("事件流标识未写入：%q, %q", saved[0].StreamID, saved[1].StreamID)
		}
		if !saved[0].RecordedAt.Equal(base.UTC()) || !saved[1].RecordedAt.Equal(base.Add(time.Second).UTC()) {
			t.Fatalf("记录时间未保留：%v, %v", saved[0].RecordedAt, saved[1].RecordedAt)
		}
		if _, err := store.Append(ctx, "run:a", 2, []Event{sampleEvent("e3", "step.approved", base.Add(2*time.Second))}); err != nil {
			t.Fatalf("追加第二批事件失败：%v", err)
		}
		loaded, err := store.Load(ctx, "run:a")
		if err != nil {
			t.Fatalf("读取事件流失败：%v", err)
		}
		if len(loaded) != 3 {
			t.Fatalf("期望 3 条事件，实际 %d", len(loaded))
		}
		for index, ev := range loaded {
			if ev.Version != int64(index+1) {
				t.Fatalf("第 %d 条事件版本应为 %d，实际 %d", index, index+1, ev.Version)
			}
		}
		if _, err := store.Append(ctx, "engagement:x", 0, []Event{sampleEvent("e4", "engagement.scope_verified", base)}); err != nil {
			t.Fatalf("追加授权流事件失败：%v", err)
		}
		all, err := store.LoadAll(ctx)
		if err != nil {
			t.Fatalf("读取全部事件失败：%v", err)
		}
		if len(all) != 4 {
			t.Fatalf("期望 4 条全部事件，实际 %d", len(all))
		}
		runIDs, err := store.StreamIDs(ctx, "run:")
		if err != nil {
			t.Fatalf("读取流列表失败：%v", err)
		}
		if len(runIDs) != 1 || runIDs[0] != "run:a" {
			t.Fatalf("流列表错误：%v", runIDs)
		}
		allIDs, err := store.StreamIDs(ctx, "")
		if err != nil {
			t.Fatalf("读取全部流列表失败：%v", err)
		}
		if len(allIDs) != 2 {
			t.Fatalf("期望 2 个事件流，实际 %d：%v", len(allIDs), allIDs)
		}
	})
}

func TestAppendVersionConflict(t *testing.T) {
	eachStore(t, func(t *testing.T, store Store) {
		ctx := context.Background()
		base := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
		if _, err := store.Append(ctx, "run:x", 0, []Event{sampleEvent("c1", "run.created", base)}); err != nil {
			t.Fatalf("首次追加失败：%v", err)
		}
		cases := []struct {
			name     string
			expected int64
		}{
			{name: "过期期望版本为零", expected: 0},
			{name: "超前期望版本", expected: 2},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				_, err := store.Append(ctx, "run:x", tc.expected, []Event{sampleEvent("c-"+tc.name, "step.proposed", base.Add(time.Second))})
				if err == nil {
					t.Fatal("期望版本冲突，但追加成功")
				}
				if !IsVersionConflict(err) {
					t.Fatalf("期望 VersionConflictError，实际 %T：%v", err, err)
				}
				var conflict *VersionConflictError
				if !errors.As(err, &conflict) {
					t.Fatalf("无法解析版本冲突：%v", err)
				}
				if conflict.Expected != tc.expected || conflict.Actual != 1 {
					t.Fatalf("冲突详情错误：期望 %d，实际 %d", conflict.Expected, conflict.Actual)
				}
				if !strings.Contains(err.Error(), "事件流版本冲突") {
					t.Fatalf("错误消息应为中文版本冲突：%v", err)
				}
			})
		}
		loaded, err := store.Load(ctx, "run:x")
		if err != nil {
			t.Fatalf("读取事件流失败：%v", err)
		}
		if len(loaded) != 1 {
			t.Fatalf("冲突后事件数量应保持 1，实际 %d", len(loaded))
		}
	})
}

func TestConcurrentAppendOnlyOneWins(t *testing.T) {
	eachStore(t, func(t *testing.T, store Store) {
		ctx := context.Background()
		base := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
		const workers = 12
		var wg sync.WaitGroup
		results := make(chan error, workers)
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func(index int) {
				defer wg.Done()
				_, err := store.Append(ctx, "run:race", 0, []Event{
					sampleEvent("race-"+string(rune('a'+index)), "run.created", base),
				})
				results <- err
			}(i)
		}
		wg.Wait()
		close(results)
		success := 0
		conflicts := 0
		other := make([]string, 0)
		for err := range results {
			switch {
			case err == nil:
				success++
			case IsVersionConflict(err):
				conflicts++
			default:
				other = append(other, err.Error())
			}
		}
		if success != 1 {
			t.Fatalf("并发追加同一期望版本应恰好 1 个成功，实际 %d；其他错误：%v", success, other)
		}
		if conflicts != workers-1 {
			t.Fatalf("应产生 %d 个版本冲突，实际 %d；其他错误：%v", workers-1, conflicts, other)
		}
		if len(other) != 0 {
			t.Fatalf("出现非版本冲突错误：%v", other)
		}
		loaded, err := store.Load(ctx, "run:race")
		if err != nil {
			t.Fatalf("读取事件流失败：%v", err)
		}
		if len(loaded) != 1 || loaded[0].Version != 1 {
			t.Fatalf("冲突竞争后应只保留 1 条版本 1 事件：%+v", loaded)
		}
	})
}

func TestAppendValidation(t *testing.T) {
	base := time.Date(2026, 4, 1, 1, 1, 1, 0, time.UTC)
	cases := []struct {
		name        string
		streamID    string
		expected    int64
		events      []Event
		errContains string
	}{
		{name: "空流标识", streamID: "", expected: 0, events: []Event{sampleEvent("v1", "run.created", base)}, errContains: "事件流标识不能为空"},
		{name: "负期望版本", streamID: "run:v", expected: -1, events: []Event{sampleEvent("v2", "run.created", base)}, errContains: "期望版本不能为负数"},
		{name: "空事件批次", streamID: "run:v", expected: 0, events: nil, errContains: "追加的事件不能为空"},
		{name: "缺少事件标识", streamID: "run:v", expected: 0, events: []Event{{Type: "run.created", Payload: json.RawMessage(`{}`), RecordedAt: base}}, errContains: "缺少唯一标识"},
		{
			name:     "批次内重复标识",
			streamID: "run:v",
			expected: 0,
			events: []Event{
				sampleEvent("dup", "run.created", base),
				sampleEvent("dup", "step.proposed", base),
			},
			errContains: "批次内事件标识重复",
		},
		{name: "缺少事件类型", streamID: "run:v", expected: 0, events: []Event{{ID: "x1", Payload: json.RawMessage(`{}`), RecordedAt: base}}, errContains: "缺少类型"},
		{name: "非法JSON载荷", streamID: "run:v", expected: 0, events: []Event{{ID: "x2", Type: "run.created", Payload: json.RawMessage(`{bad`), RecordedAt: base}}, errContains: "不是合法 JSON"},
		{name: "空载荷", streamID: "run:v", expected: 0, events: []Event{{ID: "x3", Type: "run.created", Payload: nil, RecordedAt: base}}, errContains: "不是合法 JSON"},
		{name: "缺少记录时间", streamID: "run:v", expected: 0, events: []Event{{ID: "x4", Type: "run.created", Payload: json.RawMessage(`{}`)}}, errContains: "缺少记录时间"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			eachStore(t, func(t *testing.T, store Store) {
				_, err := store.Append(context.Background(), tc.streamID, tc.expected, tc.events)
				if err == nil {
					t.Fatal("期望校验错误，但追加成功")
				}
				if IsVersionConflict(err) {
					t.Fatalf("校验错误不应被识别为版本冲突：%v", err)
				}
				if !strings.Contains(err.Error(), tc.errContains) {
					t.Fatalf("错误信息应包含 %q，实际：%v", tc.errContains, err)
				}
				loaded, loadErr := store.Load(context.Background(), "run:v")
				if loadErr != nil {
					t.Fatalf("读取空流失败：%v", loadErr)
				}
				if len(loaded) != 0 {
					t.Fatalf("校验失败不应写入任何事件，实际 %d", len(loaded))
				}
			})
		})
	}
}

func TestAppendRejectsGlobalDuplicateID(t *testing.T) {
	eachStore(t, func(t *testing.T, store Store) {
		ctx := context.Background()
		base := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
		if _, err := store.Append(ctx, "run:one", 0, []Event{sampleEvent("global-dup", "run.created", base)}); err != nil {
			t.Fatalf("首次追加失败：%v", err)
		}
		_, err := store.Append(ctx, "run:two", 0, []Event{sampleEvent("global-dup", "run.created", base)})
		if err == nil {
			t.Fatal("全局重复事件标识应被拒绝")
		}
	})
}

func TestCanceledContextIsRejected(t *testing.T) {
	eachStore(t, func(t *testing.T, store Store) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := store.Append(ctx, "run:ctx", 0, []Event{sampleEvent("ctx1", "run.created", time.Now().UTC())}); !errors.Is(err, context.Canceled) {
			t.Fatalf("追加应返回 context.Canceled，实际：%v", err)
		}
		if _, err := store.Load(ctx, "run:ctx"); !errors.Is(err, context.Canceled) {
			t.Fatalf("读取应返回 context.Canceled，实际：%v", err)
		}
		if _, err := store.LoadAll(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("读取全部应返回 context.Canceled，实际：%v", err)
		}
		if _, err := store.StreamIDs(ctx, "run:"); !errors.Is(err, context.Canceled) {
			t.Fatalf("读取流列表应返回 context.Canceled，实际：%v", err)
		}
	})
}

func TestSQLitePersistsAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "events.db")
	store, err := OpenSQLite(path)
	if err != nil {
		t.Fatalf("打开 SQLite 失败：%v", err)
	}
	ctx := context.Background()
	base := time.Date(2026, 6, 1, 8, 0, 0, 123456789, time.UTC)
	if _, err := store.Append(ctx, "run:persist", 0, []Event{sampleEvent("p1", "run.created", base)}); err != nil {
		t.Fatalf("追加失败：%v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("关闭失败：%v", err)
	}
	reopened, err := OpenSQLite(path)
	if err != nil {
		t.Fatalf("重新打开 SQLite 失败：%v", err)
	}
	defer reopened.Close()
	loaded, err := reopened.Load(ctx, "run:persist")
	if err != nil {
		t.Fatalf("重新读取失败：%v", err)
	}
	if len(loaded) != 1 || loaded[0].ID != "p1" || loaded[0].Version != 1 {
		t.Fatalf("持久化事件错误：%+v", loaded)
	}
	if !loaded[0].RecordedAt.Equal(base) {
		t.Fatalf("记录时间精度丢失：期望 %v，实际 %v", base, loaded[0].RecordedAt)
	}
	if string(loaded[0].Payload) != `{"ok":true}` {
		t.Fatalf("载荷不一致：%s", loaded[0].Payload)
	}
}

func TestStoreInputValidationForOpen(t *testing.T) {
	if _, err := OpenSQLite("   "); err == nil || !strings.Contains(err.Error(), "路径不能为空") {
		t.Fatalf("空 SQLite 路径应被拒绝：%v", err)
	}
	if _, err := OpenPostgres(""); err == nil || !strings.Contains(err.Error(), "连接串不能为空") {
		t.Fatalf("空 PostgreSQL 连接串应被拒绝：%v", err)
	}
}

func TestLoadReturnsIndependentCopies(t *testing.T) {
	store := NewMemoryStore()
	ctx := context.Background()
	base := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	ev := sampleEvent("iso1", "run.created", base)
	if _, err := store.Append(ctx, "run:iso", 0, []Event{ev}); err != nil {
		t.Fatalf("追加失败：%v", err)
	}
	loaded, err := store.Load(ctx, "run:iso")
	if err != nil {
		t.Fatalf("读取失败：%v", err)
	}
	loaded[0].Payload[0] = '['
	again, err := store.Load(ctx, "run:iso")
	if err != nil {
		t.Fatalf("再次读取失败：%v", err)
	}
	if string(again[0].Payload) != `{"ok":true}` {
		t.Fatalf("外部修改不应影响存储内容：%s", again[0].Payload)
	}
}
