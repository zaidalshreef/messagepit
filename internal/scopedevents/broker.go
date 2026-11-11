// Package scopedevents distributes capture change notifications by environment.
// Notifications contain no captured data; clients must fetch it through the API.
package scopedevents

import (
	"errors"
	"sync"
)

const (
	maxSubscribers    = 4096
	maxPerEnvironment = 128
)

var ErrCapacity = errors.New("too many live update subscribers")

// Broker coalesces notifications for each subscriber so a slow client cannot
// block storage or accumulate an unbounded queue.
type Broker struct {
	mu           sync.RWMutex
	subscribers  map[string]map[chan struct{}]struct{}
	count        int
	captures     map[string]map[chan Capture]struct{}
	captureCount int
}

// Capture identifies a committed record without including message content.
type Capture struct {
	Kind string
	ID   string
}

var defaultBroker = &Broker{}

// Subscribe registers for changes to exactly one environment. The returned
// cancellation function is safe to call more than once.
func Subscribe(environmentID string) (<-chan struct{}, func(), error) {
	return defaultBroker.subscribe(environmentID)
}

func (b *Broker) subscribe(environmentID string) (<-chan struct{}, func(), error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.count >= maxSubscribers || len(b.subscribers[environmentID]) >= maxPerEnvironment {
		return nil, nil, ErrCapacity
	}
	if b.subscribers == nil {
		b.subscribers = make(map[string]map[chan struct{}]struct{})
	}
	if b.subscribers[environmentID] == nil {
		b.subscribers[environmentID] = make(map[chan struct{}]struct{})
	}
	ch := make(chan struct{}, 1)
	b.subscribers[environmentID][ch] = struct{}{}
	b.count++
	var once sync.Once
	cancel := func() {
		once.Do(func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			delete(b.subscribers[environmentID], ch)
			b.count--
			if len(b.subscribers[environmentID]) == 0 {
				delete(b.subscribers, environmentID)
			}
		})
	}
	return ch, cancel, nil
}

// Notify announces a committed change to subscribers of this environment.
func Notify(environmentID string) {
	defaultBroker.notify(environmentID)
}

func (b *Broker) notify(environmentID string) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for ch := range b.subscribers[environmentID] {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// SubscribeCaptures receives newly committed records in one environment.
// Delivery is best effort and bounded; slow subscribers may miss events.
func SubscribeCaptures(environmentID string) (<-chan Capture, func(), error) {
	return defaultBroker.subscribeCaptures(environmentID)
}

func (b *Broker) subscribeCaptures(environmentID string) (<-chan Capture, func(), error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.captureCount >= maxSubscribers || len(b.captures[environmentID]) >= maxPerEnvironment {
		return nil, nil, ErrCapacity
	}
	if b.captures == nil {
		b.captures = make(map[string]map[chan Capture]struct{})
	}
	if b.captures[environmentID] == nil {
		b.captures[environmentID] = make(map[chan Capture]struct{})
	}
	ch := make(chan Capture, 32)
	b.captures[environmentID][ch] = struct{}{}
	b.captureCount++
	var once sync.Once
	cancel := func() {
		once.Do(func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			delete(b.captures[environmentID], ch)
			b.captureCount--
			if len(b.captures[environmentID]) == 0 {
				delete(b.captures, environmentID)
			}
		})
	}
	return ch, cancel, nil
}

// NotifyCapture publishes a committed record and the existing change signal.
func NotifyCapture(environmentID, kind, id string) {
	defaultBroker.notify(environmentID)
	defaultBroker.notifyCapture(environmentID, Capture{Kind: kind, ID: id})
}

func (b *Broker) notifyCapture(environmentID string, capture Capture) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for ch := range b.captures[environmentID] {
		select {
		case ch <- capture:
		default:
		}
	}
}
