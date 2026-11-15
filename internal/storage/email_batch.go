package storage

import (
	"context"
	"encoding/json"
	"errors"
	"net/mail"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/internal/scopedevents"
)

const (
	MaxEmailBatchMessages   = 1000
	MaxEmailBatchBytes      = 32 << 20
	MaxCaptureMetadataBytes = 10 << 10
)

var ErrEmailBatchTooLarge = errors.New("email batch exceeds capture limits")

// EmailCapture keeps blind recipients and application metadata separate from raw MIME.
type EmailCapture struct {
	Body        []byte
	BlindCopies []mail.Address
	EmailStream string              `json:",omitempty"`
	Source      *EmailCaptureSource `json:",omitempty"`
	LocalCopy   bool                `json:",omitempty"`
	// A generic local copy stores its envelope here. Provider copies use Source.
	LocalCopyRecipients []string `json:",omitempty"`
	// CallbackRecipients records the actual envelope when available; nil uses message headers.
	CallbackRecipients []string
	// Scheduled captures record that recipient selection was available at acceptance.
	CallbackRecipientSelectionKnown bool `json:",omitempty"`
	CaptureMetadata                 map[string]string
	CaptureMetadataUnavailable      bool
	Tags                            []string
	CaptureTagsUnavailable          bool
	Tracking                        *EmailTracking         `json:",omitempty"`
	TrackingUnavailable             bool                   `json:",omitempty"`
	DeliverySecurity                *EmailDeliverySecurity `json:",omitempty"`
	DeliverySecurityUnavailable     bool                   `json:",omitempty"`
}

// EmailCaptureWeight bounds raw data and expanded capture metadata.
func EmailCaptureWeight(capture EmailCapture) int {
	weight := len(capture.Body) + len(capture.EmailStream)
	if len(capture.BlindCopies) > 0 {
		blind, _ := json.Marshal(capture.BlindCopies)
		weight += 2 * len(blind)
	}
	if len(capture.CaptureMetadata) > 0 {
		metadata, _ := json.Marshal(capture.CaptureMetadata)
		weight += 2 * len(metadata)
	}
	if len(capture.Tags) > 0 {
		tags, _ := json.Marshal(capture.Tags)
		weight += 2 * len(tags)
	}
	if len(capture.CallbackRecipients) > 0 {
		recipients, _ := json.Marshal(capture.CallbackRecipients)
		weight += 2 * len(recipients)
	}
	if capture.Source != nil {
		source, _ := json.Marshal(capture.Source)
		weight += 2 * len(source)
	}
	if len(capture.LocalCopyRecipients) > 0 {
		recipients, _ := json.Marshal(capture.LocalCopyRecipients)
		weight += 2 * len(recipients)
	}
	if capture.Tracking != nil {
		tracking, _ := json.Marshal(capture.Tracking)
		weight += 2 * len(tracking)
	}
	if capture.TrackingUnavailable {
		weight += 64
	}
	if capture.DeliverySecurity != nil {
		security, _ := json.Marshal(capture.DeliverySecurity)
		weight += 2 * len(security)
	}
	if capture.DeliverySecurityUnavailable {
		weight += 64
	}
	return weight
}

// ValidEmailCaptureTags checks the shared limits and exact uniqueness of tags.
func ValidEmailCaptureTags(tags []string) bool {
	if len(tags) > maxEmailTags {
		return false
	}
	total := 0
	seen := make(map[string]bool, len(tags))
	for _, tag := range tags {
		if !ValidEmailTag(tag) || seen[tag] {
			return false
		}
		seen[tag] = true
		total += len(tag)
	}
	return total <= maxEmailTagTotal
}

// ValidCaptureMetadata reports whether fields fit the shared metadata representation.
func ValidCaptureMetadata(fields map[string]string) bool {
	for name, value := range fields {
		if name == "" || !utf8.ValidString(name) || !utf8.ValidString(value) || strings.ContainsFunc(name, unicode.IsControl) || strings.ContainsFunc(value, unicode.IsControl) {
			return false
		}
	}
	encoded, err := json.Marshal(fields)
	return err == nil && len(encoded) <= MaxCaptureMetadataBytes
}

func capturesFromBodies(bodies [][]byte) []EmailCapture {
	captures := make([]EmailCapture, len(bodies))
	for i, body := range bodies {
		captures[i].Body = body
	}
	return captures
}

// StoreEmailBatchInEnvironment commits every scoped email or none of them.
func StoreEmailBatchInEnvironment(ctx context.Context, environmentID string, bodies [][]byte, username *string) ([]string, error) {
	return StoreEmailCapturesInEnvironment(ctx, environmentID, capturesFromBodies(bodies), username)
}

// StoreEmailCapturesInEnvironment atomically saves raw messages and envelope data.
func StoreEmailCapturesInEnvironment(ctx context.Context, environmentID string, captures []EmailCapture, username *string) ([]string, error) {
	if environmentID == "" {
		return nil, ErrEnvironmentNotFound
	}
	return storeEmailBatch(ctx, environmentID, "", captures, username)
}

// StoreServiceEmailBatch rechecks a previously authenticated service identity
// in the same transaction as the entire scoped batch.
func StoreServiceEmailBatch(ctx context.Context, token ServiceToken, bodies [][]byte, username *string) ([]string, error) {
	return StoreServiceEmailCaptures(ctx, token, capturesFromBodies(bodies), username)
}

// StoreServiceEmailCaptures rechecks the scoped token in the capture transaction.
func StoreServiceEmailCaptures(ctx context.Context, token ServiceToken, captures []EmailCapture, username *string) ([]string, error) {
	if token.ID == "" || token.EnvironmentID == "" {
		return nil, ErrInvalidToken
	}
	return storeEmailBatch(ctx, token.EnvironmentID, token.ID, captures, username)
}

func storeEmailBatch(ctx context.Context, environmentID, tokenID string, captures []EmailCapture, username *string) ([]string, error) {
	if sqlDriver == "rqlite" {
		return nil, errors.New("scoped capture requires transactional SQLite")
	}
	prepared, err := prepareEmailBatch(ctx, environmentID, captures, username)
	if err != nil {
		return nil, err
	}
	if err := prepareEmailCallbackJobs(ctx, environmentID, prepared); err != nil {
		return nil, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	for _, message := range prepared {
		if err := insertPreparedEmail(ctx, tx, environmentID, message); err != nil {
			return nil, err
		}
	}
	if err := checkCaptureToken(ctx, tx, environmentID, tokenID); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(prepared))
	for _, message := range prepared {
		ids = append(ids, message.id)
		scopedevents.NotifyCapture(environmentID, "email", message.id)
	}
	return ids, nil
}

func prepareEmailBatch(ctx context.Context, environmentID string, captures []EmailCapture, username *string) ([]*preparedEmail, error) {
	if len(captures) == 0 {
		return nil, errors.New("at least one email is required")
	}
	if len(captures) > MaxEmailBatchMessages {
		return nil, ErrEmailBatchTooLarge
	}
	total := 0
	for _, capture := range captures {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		weight := EmailCaptureWeight(capture)
		if weight > MaxEmailBatchBytes-total {
			return nil, ErrEmailBatchTooLarge
		}
		total += weight
	}

	prepared := make([]*preparedEmail, 0, len(captures))
	for i := range captures {
		message, err := prepareEmail(ctx, environmentID, captures[i], username)
		if err != nil {
			return nil, err
		}
		if message == nil {
			return nil, errors.New("unable to prepare scoped email")
		}
		prepared = append(prepared, message)
	}
	return prepared, nil
}
