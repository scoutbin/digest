package main

import (
	"sync"
	"time"
)

const tick = 250 * time.Millisecond

// clock returns a fixed start time that advances by one tick per reading,
// so every capture produces the same timestamps.
type clock struct {
	mu   sync.Mutex
	next time.Time
}

func newClock() *clock {
	return &clock{next: time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)}
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := c.next
	c.next = t.Add(tick)
	return t
}
