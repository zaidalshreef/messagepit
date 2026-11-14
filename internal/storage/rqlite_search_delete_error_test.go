package storage

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/rqlite/gorqlite"
)

func TestRqliteSearchDeleteErrorClassification(t *testing.T) {
	guardErr := errors.New(rqliteSearchLimitFailure)
	diskErr := errors.New("disk I/O error")
	nearGuardErr := fmt.Errorf("%s: disk I/O error", rqliteSearchLimitFailure)
	guardResult := []gorqlite.RequestResult{{Err: guardErr}}
	cases := []struct {
		name      string
		results   []gorqlite.RequestResult
		index     int
		err       error
		wantLimit bool
		wantCause error
	}{
		{"limit", guardResult, 0, gorqlite.StatementErrors{guardErr}, true, nil},
		{"other guard failure", []gorqlite.RequestResult{{Err: diskErr}}, 0, gorqlite.StatementErrors{diskErr}, false, diskErr},
		{"similar error", []gorqlite.RequestResult{{Err: nearGuardErr}}, 0, gorqlite.StatementErrors{nearGuardErr}, false, nearGuardErr},
		{"failure at another statement", guardResult, 1, gorqlite.StatementErrors{guardErr}, false, guardErr},
		{"different returned failure", guardResult, 0, gorqlite.StatementErrors{diskErr}, false, diskErr},
		{"multiple statement failures", guardResult, 0, gorqlite.StatementErrors{guardErr, diskErr}, false, diskErr},
		{"transport failure", guardResult, 0, fmt.Errorf("request failed: %w", diskErr), false, diskErr},
		{"canceled request", guardResult, 0, context.Canceled, false, context.Canceled},
		{"deadline", guardResult, 0, errors.Join(gorqlite.StatementErrors{guardErr}, context.DeadlineExceeded), false, context.DeadlineExceeded},
		{"no statement result", nil, 0, gorqlite.StatementErrors{guardErr}, false, guardErr},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyRqliteSearchDeleteError(tc.results, tc.index, tc.err)
			if errors.Is(got, ErrSearchDeleteTooLarge) != tc.wantLimit {
				t.Fatalf("incorrect limit classification: %v", got)
			}
			if tc.wantCause != nil && !errors.Is(got, tc.wantCause) {
				t.Fatalf("lost original error: %v", got)
			}
		})
	}
}
