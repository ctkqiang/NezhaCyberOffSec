package bus

import (
	"encoding/json"
	"sync"

	"nezha_cyber_offsec/internal/eventstore"
)

type Bus struct {
	mu     sync.Mutex
	next   int
	subs   map[int]*subscriber
	closed bool
}

type subscriber struct {
	mu     sync.Mutex
	cond   *sync.Cond
	queue  []eventstore.Event
	closed bool
	out    chan eventstore.Event
	done   chan struct{}
	once   sync.Once
}

func New() *Bus {
	return &Bus{subs: make(map[int]*subscriber)}
}

func cloneEvent(ev eventstore.Event) eventstore.Event {
	payload := make(json.RawMessage, len(ev.Payload))
	copy(payload, ev.Payload)
	ev.Payload = payload
	return ev
}

func newSubscriber(buffer int) *subscriber {
	if buffer <= 0 {
		buffer = 256
	}
	s := &subscriber{
		out:  make(chan eventstore.Event, buffer),
		done: make(chan struct{}),
	}
	s.cond = sync.NewCond(&s.mu)
	go s.pump()
	return s
}

func (s *subscriber) pump() {
	defer close(s.out)
	for {
		s.mu.Lock()
		for len(s.queue) == 0 && !s.closed {
			s.cond.Wait()
		}
		if len(s.queue) == 0 && s.closed {
			s.mu.Unlock()
			return
		}
		ev := s.queue[0]
		s.queue[0] = eventstore.Event{}
		s.queue = s.queue[1:]
		s.mu.Unlock()
		select {
		case <-s.done:
			return
		case s.out <- ev:
		}
	}
}

func (s *subscriber) enqueue(ev eventstore.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.queue = append(s.queue, ev)
	s.cond.Signal()
}

func (s *subscriber) close() {
	s.once.Do(func() {
		s.mu.Lock()
		s.closed = true
		s.cond.Broadcast()
		s.mu.Unlock()
		close(s.done)
	})
}

func (b *Bus) Subscribe(buffer int) (<-chan eventstore.Event, func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		ch := make(chan eventstore.Event)
		close(ch)
		return ch, func() {}
	}
	b.next++
	id := b.next
	sub := newSubscriber(buffer)
	b.subs[id] = sub
	cancel := func() {
		b.mu.Lock()
		delete(b.subs, id)
		b.mu.Unlock()
		sub.close()
	}
	return sub.out, cancel
}

func (b *Bus) Publish(ev eventstore.Event) {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	targets := make([]*subscriber, 0, len(b.subs))
	for _, sub := range b.subs {
		targets = append(targets, sub)
	}
	b.mu.Unlock()
	for _, sub := range targets {
		sub.enqueue(cloneEvent(ev))
	}
}

func (b *Bus) Close() {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	b.closed = true
	targets := make([]*subscriber, 0, len(b.subs))
	for _, sub := range b.subs {
		targets = append(targets, sub)
	}
	b.subs = make(map[int]*subscriber)
	b.mu.Unlock()
	for _, sub := range targets {
		sub.close()
	}
}
