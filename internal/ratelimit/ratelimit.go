// Package ratelimit implements a conservative, human-like pacing limiter to
// protect the LinkedIn account from restriction.
package ratelimit

import (
	"context"
	"math/rand"
	"sync"
	"time"
)

// Category configures the token bucket for one class of actions.
type Category struct {
	PerHour float64 // sustained actions per hour
	Burst   int     // max immediate actions
}

// Defaults are the conservative pacing profiles.
var Defaults = map[string]Category{
	"official": {PerHour: 60, Burst: 10},  // official API (sanctioned): relaxed
	"post":     {PerHour: 30, Burst: 5},   // create/delete posts
	"profile":  {PerHour: 15, Burst: 3},   // profile edits (most sensitive)
	"social":   {PerHour: 25, Burst: 5},   // comments, reactions, invites, feed
}

// Limiter is a set of per-category token buckets.
type Limiter struct {
	mu     sync.Mutex
	cats   map[string]Category
	tokens map[string]float64
	last   map[string]time.Time
	rnd    *rand.Rand
}

// New creates a Limiter. Pass nil to use Defaults; overrides replace
// categories by name (pass "official" with a lower rate to be stricter).
func New(overrides map[string]Category) *Limiter {
	l := &Limiter{
		cats:   make(map[string]Category),
		tokens: make(map[string]float64),
		last:   make(map[string]time.Time),
		rnd:    rand.New(rand.NewSource(time.Now().UnixNano())),
	}
	for name, c := range Defaults {
		l.cats[name] = c
	}
	for name, c := range overrides {
		l.cats[name] = c
	}
	return l
}

// Wait blocks until a token is available for the category, adding a random
// jitter so request timing looks less robotic. Returns an error if ctx is
// cancelled while waiting.
func (l *Limiter) Wait(ctx context.Context, category string) error {
	l.mu.Lock()
	cat, ok := l.cats[category]
	if !ok {
		cat = Category{PerHour: 30, Burst: 5}
	}
	now := time.Now()
	if last, seen := l.last[category]; seen {
		l.tokens[category] += now.Sub(last).Hours() * cat.PerHour
	} else {
		l.tokens[category] = float64(cat.Burst)
	}
	if max := float64(cat.Burst); l.tokens[category] > max {
		l.tokens[category] = max
	}
	l.last[category] = now

	var wait time.Duration
	if l.tokens[category] >= 1 {
		l.tokens[category]--
	} else {
		deficit := 1 - l.tokens[category]
		wait = time.Duration(deficit / cat.PerHour * float64(time.Hour))
		// Human-like jitter: up to 25% extra delay.
		wait += time.Duration(l.rnd.Int63n(int64(wait/4) + 1))
	}
	l.mu.Unlock()

	if wait <= 0 {
		return nil
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
