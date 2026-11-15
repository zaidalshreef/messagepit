package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/mail"
	"net/textproto"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/mailaddress"
	"github.com/coreydaley/messagepit/internal/mailevents"
	"github.com/lithammer/shortuuid/v4"
)

const maxEmailCallbackJobs = 4096

var (
	ErrEmailCallbackQueueFull   = errors.New("email callback queue is full")
	ErrEmailCallbackUnavailable = errors.New("email callback configuration is unavailable")
	ErrEmailCallbackTooLarge    = errors.New("email callback data exceeds limits")
	errEmailCallbackInvalid     = errors.New("invalid email callback data")
)

type emailCallbackSource struct {
	metadata     Metadata
	recipients   []string
	raw          []byte
	messageID    string
	scenario     string
	smtpAPI      string
	notification string
}

type preparedEmailCallback struct {
	id, recordID, environmentID, target, recipient, keyFingerprint, events string
	delay                                                                  time.Duration
}

type emailCallbackSetup struct {
	environmentID, fingerprint string
	targets                    []string
	delay                      time.Duration
}

func emailCallbackRecipients(metadata Metadata, explicit []string, raw []byte) ([]string, error) {
	var values []string
	if explicit != nil {
		values = explicit
	} else {
		for _, group := range [][]*mail.Address{metadata.To, metadata.Cc, metadata.Bcc} {
			for _, address := range group {
				if address != nil {
					values = append(values, address.Address)
				}
			}
		}
	}
	if len(values) > MaxEmailBatchMessages {
		return nil, errEmailCallbackInvalid
	}
	seen := make(map[string]bool, len(values))
	result := make([]string, 0, len(values))
	var proved map[string]bool
	for _, value := range values {
		if len(value) > 2048 {
			return nil, errEmailCallbackInvalid
		}
		parsed, err := mail.ParseAddress(value)
		spec := value
		if err != nil || parsed.Name != "" || parsed.Address != value {
			if explicit != nil {
				// Explicit recipients are raw addr-spec syntax, not display names or
				// ambiguous decoded addresses. Existing unquoted values remain valid.
				if err != nil || parsed.Name != "" || mailaddress.Spec(parsed.Address) != value {
					return nil, errEmailCallbackInvalid
				}
			} else {
				// Metadata contains decoded addresses. Require proof from an original,
				// strictly parsed MIME header before restoring necessary syntax quotes.
				if proved == nil {
					proved = make(map[string]bool)
					message, readErr := mail.ReadMessage(bytes.NewReader(raw))
					if readErr == nil {
						for _, name := range []string{"To", "Cc", "Bcc"} {
							for _, value := range textproto.MIMEHeader(message.Header).Values(name) {
								addresses, parseErr := mail.ParseAddressList(value)
								if parseErr != nil {
									continue
								}
								for _, address := range addresses {
									proved[address.Address] = true
								}
							}
						}
					}
				}
				if !proved[value] {
					return nil, errEmailCallbackInvalid
				}
				spec = mailaddress.Spec(value)
				if len(spec) > 2048 {
					return nil, errEmailCallbackInvalid
				}
				parsed, err = mail.ParseAddress(spec)
				if err != nil || parsed.Name != "" || parsed.Address != value {
					return nil, errEmailCallbackInvalid
				}
			}
		}
		key := mailaddress.Key(parsed.Address)
		if !seen[key] {
			seen[key] = true
			result = append(result, spec)
		}
	}
	return result, nil
}

func emailCallbackKeyFingerprint() (string, error) {
	// A generated standalone key is not a stable scoped signing configuration.
	if config.EmailWebhookSigningKey == "" {
		return "", nil
	}
	key := config.EmailWebhookPrivateKey()
	if key == nil {
		return "", errEmailCallbackInvalid
	}
	public, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return "", errEmailCallbackInvalid
	}
	digest := sha256.Sum256(public)
	return hex.EncodeToString(digest[:]), nil
}

// EmailCallbackSigningKeyMatches prevents pending signed events using a different key.
func EmailCallbackSigningKeyMatches(expected string) (bool, error) {
	if expected == "" {
		return true, nil
	}
	current, err := emailCallbackKeyFingerprint()
	return err == nil && current == expected, err
}

// prepareEmailCallbackJobs snapshots approved destinations once for a capture batch.
func prepareEmailCallbackJobs(ctx context.Context, environmentID string, messages []*preparedEmail) error {
	setup, err := loadEmailCallbackSetup(ctx, environmentID)
	if err != nil {
		return err
	}
	return prepareEmailCallbackJobsFromSetup(ctx, setup, messages)
}

// Load the policy before a write transaction: managed settings use the DB's
// single connection and cannot be read separately while that transaction holds it.
func loadEmailCallbackSetup(ctx context.Context, environmentID string) (*emailCallbackSetup, error) {
	if environmentID == "" {
		return nil, nil
	}
	policy, present, err := LoadReceiverPolicy(ctx, EmailEventPolicy, config.ScopedEmailCallbackPolicyFile, environmentID)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrEmailCallbackUnavailable
	}
	if !present {
		return nil, nil
	}
	targets := policy.EnvironmentURLs(environmentID)
	if len(targets) == 0 {
		return nil, nil
	}
	fingerprint, err := emailCallbackKeyFingerprint()
	if err != nil || config.EmailWebhookEventDelay < 0 {
		return nil, ErrEmailCallbackUnavailable
	}
	return &emailCallbackSetup{environmentID: environmentID, targets: targets, fingerprint: fingerprint, delay: min(config.EmailWebhookEventDelay, 10*time.Second)}, nil
}

func prepareEmailCallbackJobsFromSetup(ctx context.Context, setup *emailCallbackSetup, messages []*preparedEmail) error {
	if setup == nil {
		return nil
	}
	jobs := 0
	for _, message := range messages {
		if err := ctx.Err(); err != nil {
			return err
		}
		if message.callbackSource == nil {
			return errEmailCallbackInvalid
		}
		source := message.callbackSource
		recipients, err := emailCallbackRecipients(source.metadata, source.recipients, source.raw)
		if err != nil {
			return err
		}
		if len(recipients) > (maxEmailCallbackJobs-jobs)/len(setup.targets) {
			return ErrEmailCallbackQueueFull
		}
		jobs += len(recipients) * len(setup.targets)
		categories, arguments, scalar := mailevents.EventMetadata(source.smtpAPI, source.notification)
		for _, recipient := range recipients {
			events, err := mailevents.Prepare(mailevents.Message{Email: recipient, MessageID: source.messageID, Categories: categories, CategoryIsScalar: scalar, UniqueArgs: arguments, Scenario: source.scenario})
			if err != nil {
				return errEmailCallbackInvalid
			}
			encoded, err := json.Marshal(events)
			if err != nil {
				return errEmailCallbackInvalid
			}
			if len(encoded) > 65536 {
				return ErrEmailCallbackTooLarge
			}
			for _, target := range setup.targets {
				message.callbackJobs = append(message.callbackJobs, preparedEmailCallback{id: shortuuid.New(), recordID: message.id, environmentID: setup.environmentID, target: target, recipient: recipient, keyFingerprint: setup.fingerprint, events: string(encoded), delay: setup.delay})
			}
		}
	}
	return nil
}

func insertPreparedEmailCallbacks(ctx context.Context, tx recordExecer, callbacks []preparedEmailCallback) error {
	for _, job := range callbacks {
		now := time.Now().UnixMilli()
		query := `INSERT INTO ` + tenant("email_callback_reports") + ` (ID, RecordID, EnvironmentID, State, Attempts, Updated) VALUES (?, ?, ?, ?, '[]', ?)`
		result, err := tx.ExecContext(ctx, query, job.id, job.recordID, job.environmentID, CallbackPending, now)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if count != 1 {
			return errEmailCallbackInvalid
		}
		query = `INSERT INTO ` + tenant("email_callback_jobs") + ` (ID, RecordID, EnvironmentID, CallbackURL, Recipient, KeyFingerprint, Events, DelayMS, NextAt)
			SELECT ?, ?, ?, ?, ?, ?, ?, ?, ? WHERE (SELECT COUNT(*) FROM ` + tenant("email_callback_jobs") + `) < ?`
		result, err = tx.ExecContext(ctx, query, job.id, job.recordID, job.environmentID, job.target, job.recipient, job.keyFingerprint, job.events, job.delay.Milliseconds(), now, maxEmailCallbackJobs)
		if err != nil {
			return err
		}
		count, err = result.RowsAffected()
		if err != nil {
			return err
		}
		if count != 1 {
			return ErrEmailCallbackQueueFull
		}
	}
	return nil
}
