package storage

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
)

func TestEmailCallbackPolicyLookupPropagatesContext(t *testing.T) {
	emailCallbackWorkspace(t)
	config.ScopedEmailCallbackPolicyFile = ""
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	deadline, stop := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer stop()
	for _, tc := range []struct {
		name string
		ctx  context.Context
		want error
	}{
		{"canceled", canceled, context.Canceled},
		{"deadline", deadline, context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := prepareEmailCallbackJobs(tc.ctx, LegacyEnvironmentID, nil); !errors.Is(err, tc.want) {
				t.Fatalf("callback policy lookup returned %v, want %v", err, tc.want)
			}
		})
	}
}
