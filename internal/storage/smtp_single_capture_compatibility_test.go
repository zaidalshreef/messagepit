package storage

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/coreydaley/messagepit/config"
)

func smtpManyRecipientCapture(capture EmailCapture, count int) EmailCapture {
	capture.CallbackRecipients = make([]string, count)
	for i := range capture.CallbackRecipients {
		capture.CallbackRecipients[i] = fmt.Sprintf("recipient-%04d@example.test", i)
	}
	return capture
}

func TestSMTPSingleSuppressionPreservesLargeEnvelope(t *testing.T) {
	for _, scheduled := range []bool{false, true} {
		t.Run(fmt.Sprint(scheduled), func(t *testing.T) {
			f, tokenID, captures := sharedSuppressionFixture(t, "open")
			// An absent callback policy previously allowed this SMTP envelope.
			config.ScopedEmailCallbackPolicyFile = ""
			capture := smtpManyRecipientCapture(captures[0], MaxEmailBatchMessages+1)
			capture.CallbackRecipients[len(capture.CallbackRecipients)-1] = "blocked@EXAMPLE.test"
			due := time.Now().UTC().Add(time.Hour).Truncate(time.Millisecond)
			accept := func() (string, error) {
				if scheduled {
					item, err := QueueEmailCapturesRejectingSuppressions(f.ctx, f.env, tokenID, []EmailCapture{capture}, nil, due)
					return item.ID, err
				}
				return StoreEmailCaptureRejectingSuppressions(f.ctx, f.env, tokenID, capture, nil)
			}
			if id, err := accept(); id != "" || !errors.Is(err, ErrEmailRecipientSuppressed) {
				t.Fatalf("last recipient was not checked: %q, %v", id, err)
			}
			sharedSuppressionCounts(t, map[string]int{"mailbox": 0, "message_ownership": 0, "email_callback_jobs": 0, "scheduled_emails": 0})
			if _, err := ChangeEmailSuppressions(f.ctx, f.env, []string{"blocked@example.test"}, true); err != nil {
				t.Fatal(err)
			}
			id, err := accept()
			if err != nil || id == "" {
				t.Fatalf("unlisted large envelope was rejected: %q, %v", id, err)
			}
			if scheduled {
				items, err := ListScheduledEmails(f.ctx, f.env)
				if err != nil || len(items) != 1 || items[0].ID != id {
					t.Fatalf("scheduled item missing: %v", err)
				}
				if _, err := ChangeEmailSuppressions(f.ctx, f.env, []string{"blocked@example.test"}, false); err != nil {
					t.Fatal(err)
				}
				if err := processScheduledEmails(f.ctx, due.Add(time.Second)); err != nil {
					t.Fatalf("accepted scheduled item did not release: %v", err)
				}
			}
			sharedSuppressionCounts(t, map[string]int{"mailbox": 1, "message_ownership": 1, "email_callback_jobs": 0, "scheduled_emails": 0})
		})
	}
}

func TestSMTPSingleSuppressionKeepsConfiguredCallbackLimit(t *testing.T) {
	f, tokenID, captures := sharedSuppressionFixture(t, "open")
	capture := smtpManyRecipientCapture(captures[0], MaxEmailBatchMessages+1)
	if _, err := StoreEmailCaptureInEnvironment(f.ctx, f.env, capture, nil); !errors.Is(err, errEmailCallbackInvalid) {
		t.Fatalf("original callback limit changed: %v", err)
	}
	if _, err := StoreEmailCaptureRejectingSuppressions(f.ctx, f.env, tokenID, capture, nil); !errors.Is(err, errEmailCallbackInvalid) {
		t.Fatalf("new path did not preserve callback limit: %v", err)
	}
	sharedSuppressionCounts(t, map[string]int{"mailbox": 0, "email_callback_jobs": 0, "scheduled_emails": 0})
}

func TestSMTPSingleSuppressionPreservesWeightAndQueueLimits(t *testing.T) {
	f, tokenID, captures := sharedSuppressionFixture(t, "open")
	config.ScopedEmailCallbackPolicyFile = ""
	capture := captures[0]
	// Long repeated RCPTs can exceed the expanded batch accounting even with
	// a small DATA body. The old ordinary single-capture path did not apply it.
	recipient := strings.Repeat("a", 1010) + "@x.test"
	count := MaxEmailBatchBytes/(2*len(recipient)) + 10
	capture.CallbackRecipients = make([]string, count)
	for i := range capture.CallbackRecipients {
		capture.CallbackRecipients[i] = recipient
	}
	if weight := EmailCaptureWeight(capture); weight <= MaxEmailBatchBytes {
		t.Fatalf("fixture weight %d is below batch limit", weight)
	}
	if id, err := StoreEmailCaptureInEnvironment(f.ctx, f.env, capture, nil); err != nil || id == "" {
		t.Fatalf("original single capture did not accept fixture: %q, %v", id, err)
	}
	if id, err := StoreEmailCaptureRejectingSuppressions(f.ctx, f.env, tokenID, capture, nil); err != nil || id == "" {
		t.Fatalf("new single capture imposed batch weight limit: %q, %v", id, err)
	}
	if _, err := QueueEmailCapturesRejectingSuppressions(f.ctx, f.env, tokenID, []EmailCapture{capture}, nil, time.Now().Add(time.Hour)); !errors.Is(err, ErrEmailBatchTooLarge) {
		t.Fatalf("scheduled queue lost its existing weight limit: %v", err)
	}
	sharedSuppressionCounts(t, map[string]int{"mailbox": 2, "email_callback_jobs": 0, "scheduled_emails": 0})
}
