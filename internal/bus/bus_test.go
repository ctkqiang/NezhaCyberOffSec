package bus

import (
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"nezha_cyber_offsec/internal/eventstore"
)

func sampleEvent(index int) eventstore.Event {
	return eventstore.Event{
		ID:         fmt.Sprintf("evt-%d", index),
		StreamID:   "run:run-1",
		Version:    int64(index),
		Type:       "step.proposed",
		Payload:    json.RawMessage(fmt.Sprintf(`{"step_id":"step-%d"}`, index)),
		RecordedAt: time.Date(2026, 7, 1, 10, 0, index, 0, time.UTC),
	}
}

func receiveEvent(t *testing.T, ch <-chan eventstore.Event, timeout time.Duration) eventstore.Event {
	t.Helper()
	select {
	case ev, ok := <-ch:
		if !ok {
			t.Fatalf("订阅通道已关闭，未收到预期事件")
		}
		return ev
	case <-time.After(timeout):
		t.Fatalf("等待事件超时")
	}
	return eventstore.Event{}
}

func waitClosed(t *testing.T, ch <-chan eventstore.Event, timeout time.Duration) {
	t.Helper()
	deadline := time.After(timeout)
	for {
		select {
		case _, ok := <-ch:
			if !ok {
				return
			}
		case <-deadline:
			t.Fatalf("等待订阅通道关闭超时")
		}
	}
}

func TestPublishDeliversInOrder(t *testing.T) {
	b := New()
	defer b.Close()
	ch, cancel := b.Subscribe(4)
	defer cancel()
	for i := 1; i <= 20; i++ {
		b.Publish(sampleEvent(i))
	}
	for i := 1; i <= 20; i++ {
		ev := receiveEvent(t, ch, time.Second)
		if ev.ID != fmt.Sprintf("evt-%d", i) {
			t.Fatalf("事件顺序错误：期望 evt-%d，实际 %s", i, ev.ID)
		}
		if ev.Version != int64(i) {
			t.Fatalf("事件版本错误：期望 %d，实际 %d", i, ev.Version)
		}
		if string(ev.Payload) != fmt.Sprintf(`{"step_id":"step-%d"}`, i) {
			t.Fatalf("事件载荷被修改：%s", ev.Payload)
		}
	}
}

func TestMultipleSubscribersReceiveIndependently(t *testing.T) {
	b := New()
	defer b.Close()
	ch1, cancel1 := b.Subscribe(1)
	defer cancel1()
	ch2, cancel2 := b.Subscribe(1)
	defer cancel2()
	for i := 1; i <= 50; i++ {
		b.Publish(sampleEvent(i))
	}
	for i := 1; i <= 50; i++ {
		ev := receiveEvent(t, ch2, time.Second)
		if ev.ID != fmt.Sprintf("evt-%d", i) {
			t.Fatalf("第二个订阅者事件顺序错误：期望 evt-%d，实际 %s", i, ev.ID)
		}
	}
	for i := 1; i <= 50; i++ {
		ev := receiveEvent(t, ch1, time.Second)
		if ev.ID != fmt.Sprintf("evt-%d", i) {
			t.Fatalf("第一个订阅者事件顺序错误：期望 evt-%d，实际 %s", i, ev.ID)
		}
	}
}

func TestPublishReturnsWithoutSlowConsumer(t *testing.T) {
	b := New()
	defer b.Close()
	ch, cancel := b.Subscribe(1)
	defer cancel()
	const total = 500
	started := time.Now()
	for i := 1; i <= total; i++ {
		b.Publish(sampleEvent(i))
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("慢消费者阻塞了发布：耗时 %s", elapsed)
	}
	for i := 1; i <= total; i++ {
		ev := receiveEvent(t, ch, time.Second)
		if ev.ID != fmt.Sprintf("evt-%d", i) {
			t.Fatalf("积压事件顺序错误：期望 evt-%d，实际 %s", i, ev.ID)
		}
	}
}

func TestPayloadCloneIsolation(t *testing.T) {
	b := New()
	defer b.Close()
	ch1, cancel1 := b.Subscribe(4)
	defer cancel1()
	ch2, cancel2 := b.Subscribe(4)
	defer cancel2()
	original := eventstore.Event{
		ID:         "evt-shared",
		StreamID:   "run:run-1",
		Version:    1,
		Type:       "step.proposed",
		Payload:    json.RawMessage(`{"target":"example.com"}`),
		RecordedAt: time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC),
	}
	b.Publish(original)
	original.Payload[0] = 'X'
	original.ID = "evt-mutated"
	first := receiveEvent(t, ch1, time.Second)
	second := receiveEvent(t, ch2, time.Second)
	for _, ev := range []eventstore.Event{first, second} {
		if ev.ID != "evt-shared" {
			t.Fatalf("事件被发布后修改污染：%s", ev.ID)
		}
		if string(ev.Payload) != `{"target":"example.com"}` {
			t.Fatalf("载荷被发布后修改污染：%s", ev.Payload)
		}
	}
	first.Payload[0] = 'Y'
	if string(second.Payload) != `{"target":"example.com"}` {
		t.Fatalf("不同订阅者的载荷未隔离：%s", second.Payload)
	}
}

func TestCancelClosesChannelAndStopsDelivery(t *testing.T) {
	b := New()
	defer b.Close()
	ch, cancel := b.Subscribe(8)
	for i := 1; i <= 3; i++ {
		b.Publish(sampleEvent(i))
	}
	for i := 1; i <= 3; i++ {
		receiveEvent(t, ch, time.Second)
	}
	cancel()
	waitClosed(t, ch, time.Second)
	cancel()
	b.Publish(sampleEvent(4))
	b.Publish(sampleEvent(5))
	if _, ok := <-ch; ok {
		t.Fatalf("取消订阅后仍收到事件")
	}
	other, cancelOther := b.Subscribe(4)
	defer cancelOther()
	b.Publish(sampleEvent(6))
	ev := receiveEvent(t, other, time.Second)
	if ev.ID != "evt-6" {
		t.Fatalf("取消一个订阅者影响了其他订阅者：%s", ev.ID)
	}
}

func TestDefaultBufferWhenNonPositive(t *testing.T) {
	for _, buffer := range []int{0, -1, -100} {
		b := New()
		ch, cancel := b.Subscribe(buffer)
		started := time.Now()
		for i := 1; i <= 300; i++ {
			b.Publish(sampleEvent(i))
		}
		if elapsed := time.Since(started); elapsed > 2*time.Second {
			b.Close()
			cancel()
			t.Fatalf("缓冲区 %d 下发布被阻塞：耗时 %s", buffer, elapsed)
		}
		for i := 1; i <= 300; i++ {
			ev := receiveEvent(t, ch, time.Second)
			if ev.ID != fmt.Sprintf("evt-%d", i) {
				b.Close()
				cancel()
				t.Fatalf("缓冲区 %d 下事件顺序错误：期望 evt-%d，实际 %s", buffer, i, ev.ID)
			}
		}
		cancel()
		b.Close()
	}
}

func TestCloseClosesAllSubscribersAndRejectsNew(t *testing.T) {
	b := New()
	ch1, cancel1 := b.Subscribe(4)
	ch2, cancel2 := b.Subscribe(4)
	defer cancel1()
	defer cancel2()
	b.Publish(sampleEvent(1))
	receiveEvent(t, ch1, time.Second)
	receiveEvent(t, ch2, time.Second)
	b.Close()
	waitClosed(t, ch1, time.Second)
	waitClosed(t, ch2, time.Second)
	b.Close()
	b.Publish(sampleEvent(2))
	cancel1()
	cancel2()
	late, lateCancel := b.Subscribe(4)
	defer lateCancel()
	if _, ok := <-late; ok {
		t.Fatalf("关闭后的总线仍返回可用订阅通道")
	}
	lateCancel()
}

func TestConcurrentPublishSubscribe(t *testing.T) {
	b := New()
	defer b.Close()
	const publishers = 6
	const perPublisher = 40
	const total = publishers * perPublisher
	ch1, cancel1 := b.Subscribe(8)
	defer cancel1()
	ch2, cancel2 := b.Subscribe(8)
	defer cancel2()
	collect := func(ch <-chan eventstore.Event) map[string]int {
		seen := make(map[string]int, total)
		for i := 0; i < total; i++ {
			ev := receiveEvent(t, ch, 3*time.Second)
			seen[ev.ID]++
		}
		return seen
	}
	var collectors sync.WaitGroup
	results := make(chan map[string]int, 2)
	collectors.Add(2)
	go func() {
		defer collectors.Done()
		results <- collect(ch1)
	}()
	go func() {
		defer collectors.Done()
		results <- collect(ch2)
	}()
	var wg sync.WaitGroup
	for p := 0; p < publishers; p++ {
		wg.Add(1)
		go func(publisher int) {
			defer wg.Done()
			for i := 0; i < perPublisher; i++ {
				index := publisher*perPublisher + i + 1
				b.Publish(eventstore.Event{
					ID:         fmt.Sprintf("evt-%d", index),
					StreamID:   "run:run-1",
					Version:    int64(index),
					Type:       "step.proposed",
					Payload:    json.RawMessage(fmt.Sprintf(`{"index":%d}`, index)),
					RecordedAt: time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC),
				})
			}
		}(p)
	}
	wg.Wait()
	collectors.Wait()
	close(results)
	for seen := range results {
		if len(seen) != total {
			t.Fatalf("订阅者收到的事件种类数错误：期望 %d，实际 %d", total, len(seen))
		}
		for index := 1; index <= total; index++ {
			id := fmt.Sprintf("evt-%d", index)
			if seen[id] != 1 {
				t.Fatalf("事件 %s 投递次数错误：%d", id, seen[id])
			}
		}
	}
}
