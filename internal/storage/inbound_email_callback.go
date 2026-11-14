package storage

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode"

	"github.com/coreydaley/messagepit/internal/inboundemail"
	"github.com/coreydaley/messagepit/internal/scopedevents"
	"github.com/coreydaley/messagepit/internal/websession"
	"github.com/google/uuid"
)

const IncomingEmailEventName = "incoming"

// IncomingEmailEvent is private queue metadata, not the email payload.
type IncomingEmailEvent struct {
	EventID        string                      `json:"event_id"`
	Digest         string                      `json:"digest"`
	Origin         string                      `json:"origin"`
	TokenID        string                      `json:"token_id,omitempty"`
	PayloadVersion inboundemail.PayloadVersion `json:"payload_version,omitempty"`
}

// ParseIncomingEmailCallback validates the authority and stable payload identity.
func ParseIncomingEmailCallback(job *EmailCallbackJob) (IncomingEmailEvent, bool) {
	var event IncomingEmailEvent
	if job == nil || len(job.Events) != 1 || job.Events[0].Name != IncomingEmailEventName || len(job.Events[0].Body) == 0 || len(job.Events[0].Body) > 1024 || job.KeyFingerprint != "" || job.Delay != 0 {
		return event, false
	}
	decoder := json.NewDecoder(bytes.NewReader(job.Events[0].Body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&event); err != nil {
		return IncomingEmailEvent{}, false
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		return IncomingEmailEvent{}, false
	}
	if !inboundemail.ValidPayloadVersion(event.PayloadVersion) {
		return IncomingEmailEvent{}, false
	}
	id, err := uuid.Parse(event.EventID)
	if err != nil || id.String() != event.EventID || event.EventID != job.ID || len(event.Digest) != 64 || strings.ToLower(event.Digest) != event.Digest {
		return IncomingEmailEvent{}, false
	}
	digest, err := hex.DecodeString(event.Digest)
	if err != nil || len(digest) != 32 {
		return IncomingEmailEvent{}, false
	}
	if len(event.TokenID) > 128 || strings.ContainsFunc(event.TokenID, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_' && r != '.'
	}) {
		return IncomingEmailEvent{}, false
	}
	switch event.Origin {
	case CallbackOriginOpen, CallbackOriginLocal:
		if event.TokenID != "" {
			return IncomingEmailEvent{}, false
		}
	case CallbackOriginService:
		if event.TokenID == "" {
			return IncomingEmailEvent{}, false
		}
	default:
		return IncomingEmailEvent{}, false
	}
	return event, true
}

// QueueIncomingEmailCallback atomically creates work and content-free activity.
func QueueIncomingEmailCallback(ctx context.Context, job EmailCallbackJob) error {
	event, ok := ParseIncomingEmailCallback(&job)
	if !ok || !validEmailCallbackJob(&job) || job.Step != 0 || job.Attempt != 0 || job.LeaseToken != "" {
		return errEmailCallbackInvalid
	}
	if service, ok := websession.CurrentServicePrincipal(ctx); ok {
		if event.Origin != CallbackOriginService || event.TokenID != service.ID || service.ID == "" {
			return ErrEnvironmentNotFound
		}
	} else {
		principal, ok := websession.CurrentPrincipal(ctx)
		if !ok || principal.Issuer == websession.OpenIssuer && event.Origin != CallbackOriginOpen || principal.Issuer == websession.LocalIssuer && event.Origin != CallbackOriginLocal || principal.Issuer != websession.OpenIssuer && principal.Issuer != websession.LocalIssuer {
			return ErrEnvironmentNotFound
		}
	}
	encoded, err := json.Marshal(job.Events)
	if err != nil || len(encoded) > 65536 {
		return errEmailCallbackInvalid
	}
	err = withEnvironmentWrite(ctx, job.EnvironmentID, func(ctx context.Context, tx *sql.Tx) error {
		// Lock before reading ownership, so a concurrent deletion cannot be missed.
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+tenant("email_callback_jobs")+` WHERE 0`); err != nil {
			return err
		}
		query := fmt.Sprintf(`SELECT EXISTS(SELECT 1 FROM %s AS m WHERE m.ID = ? AND %s)`, tenant("mailbox"), ownershipPredicate("m.ID"))
		var owned bool
		if err := tx.QueryRowContext(ctx, query, job.RecordID, "email", LegacyEnvironmentID, job.EnvironmentID).Scan(&owned); err != nil {
			return err
		}
		if !owned {
			return ErrRecordNotFound
		}
		return insertPreparedEmailCallbacks(ctx, tx, []preparedEmailCallback{{
			id: job.ID, recordID: job.RecordID, environmentID: job.EnvironmentID,
			target: job.CallbackURL, recipient: job.Recipient, events: string(encoded),
		}})
	})
	if err == nil {
		scopedevents.Notify(job.EnvironmentID)
	}
	return err
}
