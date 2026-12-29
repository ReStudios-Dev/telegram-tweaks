// Package fanout holds what every "do it in several chats" service needs.
package fanout

import (
	"sync"

	"tgtweaks/internal/domain"
)

const (
	MaxTargets = 20 // per request, to stay clear of Telegram's flood limits
	parallel   = 4
)

// Targets removes duplicates and checks the size of a batch.
func Targets(ids []string) ([]string, error) {
	seen := map[string]bool{}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	if len(out) == 0 {
		return nil, domain.NewError("NO_TARGETS")
	}
	if len(out) > MaxTargets {
		return nil, domain.NewError("TOO_MANY_TARGETS")
	}
	return out, nil
}

// Each runs fn for all items, a few at a time, keeping the order.
func Each[T, R any](in []T, fn func(T) R) []R {
	out := make([]R, len(in))
	sem := make(chan struct{}, parallel)
	var wg sync.WaitGroup
	for i, v := range in {
		sem <- struct{}{}
		wg.Go(func() {
			defer func() { <-sem }()
			out[i] = fn(v)
		})
	}
	wg.Wait()
	return out
}
