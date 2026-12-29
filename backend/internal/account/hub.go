package account

import "sync"

// Hub fans events out to every connection of an account, which keeps several
// tabs and devices in sync.
type Hub[T any] struct {
	mu   sync.Mutex
	subs map[int64]map[int]func(T)
	next int
}

func NewHub[T any]() *Hub[T] { return &Hub[T]{subs: map[int64]map[int]func(T){}} }

// Subscribe registers fn, which must not block. The result unsubscribes.
func (h *Hub[T]) Subscribe(id int64, fn func(T)) func() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.next++
	n := h.next
	if h.subs[id] == nil {
		h.subs[id] = map[int]func(T){}
	}
	h.subs[id][n] = fn
	return func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.subs[id], n)
		if len(h.subs[id]) == 0 {
			delete(h.subs, id)
		}
	}
}

func (h *Hub[T]) Publish(id int64, v T) {
	h.mu.Lock()
	fns := make([]func(T), 0, len(h.subs[id]))
	for _, fn := range h.subs[id] {
		fns = append(fns, fn)
	}
	h.mu.Unlock()
	for _, fn := range fns {
		fn(v)
	}
}
