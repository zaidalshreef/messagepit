package apiv1

import (
	"context"
	"errors"
	"sync"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"
	"github.com/coreydaley/messagepit/internal/push"
	"github.com/coreydaley/messagepit/internal/scopedevents"
)

const maxOTPPushSessions = 1024

type otpDelivery struct {
	subscription webpush.Subscription
	authorized   func(context.Context) bool
	lookup       func(context.Context, scopedevents.Capture) (string, error)
	send         func(context.Context, webpush.Subscription, string) error
}

type otpPushEntry struct {
	environment string
	cancel      context.CancelFunc
}

// otpPushManager is intentionally in memory: subscriptions end with the local
// session or server process and cannot outlive its authorization boundary.
type otpPushManager struct {
	mu      sync.Mutex
	entries map[context.Context]*otpPushEntry
}

func newOTPPushManager() *otpPushManager {
	return &otpPushManager{entries: make(map[context.Context]*otpPushEntry)}
}

func (m *otpPushManager) enabled(lifetime context.Context, environment string) bool {
	if lifetime == nil || lifetime.Err() != nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	entry := m.entries[lifetime]
	return entry != nil && entry.environment == environment
}

func (m *otpPushManager) enable(lifetime context.Context, environment string, delivery otpDelivery) error {
	if lifetime == nil || lifetime.Err() != nil || environment == "" {
		return errors.New("active session required")
	}
	events, unsubscribe, err := scopedevents.SubscribeCaptures(environment)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(lifetime)
	entry := &otpPushEntry{environment: environment, cancel: cancel}
	m.mu.Lock()
	old := m.entries[lifetime]
	if old == nil && len(m.entries) >= maxOTPPushSessions {
		m.mu.Unlock()
		cancel()
		unsubscribe()
		return scopedevents.ErrCapacity
	}
	m.entries[lifetime] = entry
	if old != nil {
		old.cancel()
	}
	m.mu.Unlock()
	go m.run(ctx, lifetime, entry, events, unsubscribe, delivery)
	return nil
}

func (m *otpPushManager) disable(lifetime context.Context, environment string) {
	m.mu.Lock()
	entry := m.entries[lifetime]
	if entry != nil && entry.environment == environment {
		delete(m.entries, lifetime)
		entry.cancel()
	}
	m.mu.Unlock()
}

func (m *otpPushManager) run(ctx, lifetime context.Context, entry *otpPushEntry, events <-chan scopedevents.Capture, unsubscribe func(), delivery otpDelivery) {
	defer unsubscribe()
	defer func() {
		entry.cancel()
		m.mu.Lock()
		if m.entries[lifetime] == entry {
			delete(m.entries, lifetime)
		}
		m.mu.Unlock()
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case record := <-events:
			if ctx.Err() != nil {
				return
			}
			check, cancel := context.WithTimeout(ctx, 2*time.Second)
			allowed := delivery.authorized(check)
			cancel()
			if !allowed {
				return
			}
			code, err := delivery.lookup(ctx, record)
			if err != nil || ctx.Err() != nil {
				continue
			}
			check, cancel = context.WithTimeout(ctx, 2*time.Second)
			allowed = delivery.authorized(check)
			cancel()
			if !allowed || ctx.Err() != nil {
				return
			}
			sendCtx, stop := context.WithTimeout(ctx, 10*time.Second)
			err = delivery.send(sendCtx, delivery.subscription, code)
			stop()
			if errors.Is(err, push.ErrExpired) {
				return
			}
		}
	}
}
