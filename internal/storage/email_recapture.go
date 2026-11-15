package storage

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/mail"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/inboundemail"
	"github.com/coreydaley/messagepit/internal/mailaddress"
	"github.com/coreydaley/messagepit/internal/scopedevents"
	"github.com/leporo/sqlf"
)

var (
	ErrInvalidEmailRecapture     = errors.New("invalid local email copy")
	ErrEmailRecaptureChanged     = errors.New("source email changed during local copy")
	ErrEmailRecaptureUnavailable = errors.New("local email copy unavailable")
)

// RecapturedEmail identifies the newly captured local copy. MessageID remains
// the original MIME Message-ID; this operation never claims email delivery.
type RecapturedEmail struct {
	ID, MessageID string
}

// Bound concurrent decoding, parsing and comparison of source message bodies.
var emailRecaptureSlots = make(chan struct{}, 2)

type emailRecaptureSnapshot struct {
	messageID        string
	size, storedSize int64
	compression      int
	metadataJSON     string
	encoded          []byte
	metadata         Metadata
	tags             []string
}

func emailRecaptureLock(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, `UPDATE `+tenant("mailbox")+` SET ID=ID WHERE 0`)
	return err
}

func readEmailRecaptureSnapshot(ctx context.Context, reader sqlf.Executor, environmentID, id, sourceUsername, sourceDomain string) (emailRecaptureSnapshot, error) {
	return readEmailSnapshot(ctx, reader, environmentID, id, sourceUsername, sourceDomain, MaxEmailBatchBytes)
}

func readEmailSnapshot(ctx context.Context, reader sqlf.Executor, environmentID, id, sourceUsername, sourceDomain string, maximum int64) (emailRecaptureSnapshot, error) {
	var snapshot emailRecaptureSnapshot
	query := fmt.Sprintf(`SELECT m.MessageID, m.Size, d.Compressed, length(CAST(d.Email AS BLOB)),
		CASE WHEN length(CAST(m.Metadata AS BLOB)) <= ? THEN m.Metadata ELSE NULL END,
		CASE WHEN m.Size >= 0 AND m.Size <= ? AND length(CAST(d.Email AS BLOB)) <= ? THEN d.Email ELSE NULL END
		FROM %s m JOIN %s d ON d.ID = m.ID WHERE m.ID = ?`, tenant("mailbox"), tenant("mailbox_data"))
	args := []any{MaxEmailBatchBytes, maximum, maximum + (1 << 20), id}
	if environmentID != "" {
		query += ` AND ` + ownershipPredicate("m.ID")
		args = append(args, "email", LegacyEnvironmentID, environmentID)
	}
	if sourceUsername != "" {
		safe := `CASE WHEN json_valid(m.Metadata) THEN m.Metadata ELSE '{}' END`
		query += ` AND json_extract(` + safe + `, '$.Username') = ? AND json_extract(` + safe + `, '$.Source.Domain') = ?`
		args = append(args, sourceUsername, sourceDomain)
	}
	var metadata sql.NullString
	var storedSize sql.NullInt64
	err := reader.QueryRowContext(ctx, query, args...).Scan(&snapshot.messageID, &snapshot.size, &snapshot.compression, &storedSize, &metadata, &snapshot.encoded)
	if errors.Is(err, sql.ErrNoRows) {
		return snapshot, ErrRecordNotFound
	}
	if err != nil {
		if ctx.Err() != nil {
			return snapshot, ctx.Err()
		}
		return snapshot, unreadableCapture("email")
	}
	if snapshot.size < 0 || !storedSize.Valid || storedSize.Int64 < 0 || !metadata.Valid {
		return snapshot, unreadableCapture("email")
	}
	snapshot.storedSize, snapshot.metadataJSON = storedSize.Int64, metadata.String
	if snapshot.size > maximum || snapshot.storedSize > maximum+(1<<20) {
		return snapshot, ErrEmailBatchTooLarge
	}
	if snapshot.compression != 0 && snapshot.compression != 1 || int64(len(snapshot.encoded)) != snapshot.storedSize {
		return snapshot, unreadableCapture("email")
	}
	snapshot.metadata, err = decodeEmailMetadata(snapshot.metadataJSON)
	if err != nil {
		return snapshot, unreadableCapture("email")
	}
	if sourceUsername != "" && (snapshot.metadata.Username != sourceUsername || snapshot.metadata.Source == nil || snapshot.metadata.Source.Domain != sourceDomain) {
		return snapshot, ErrRecordNotFound
	}
	snapshot.tags, err = getMessageTags(ctx, reader, id)
	if err != nil {
		return snapshot, err
	}
	if !ValidEmailCaptureTags(snapshot.tags) {
		return snapshot, unreadableCapture("email")
	}
	return snapshot, ctx.Err()
}

func sameEmailRecaptureSnapshot(a, b emailRecaptureSnapshot) bool {
	return a.messageID == b.messageID && a.size == b.size && a.storedSize == b.storedSize && a.compression == b.compression &&
		a.metadataJSON == b.metadataJSON && bytes.Equal(a.encoded, b.encoded) && slices.Equal(a.tags, b.tags)
}

func prepareLocalEmailCopy(ctx context.Context, environmentID string, snapshot emailRecaptureSnapshot, recipients []string, sourceUsername, sourceDomain string) (*preparedEmail, error) {
	raw, err := decodeBoundedStoredEmail(ctx, snapshot.size, snapshot.storedSize, snapshot.compression, snapshot.encoded, MaxEmailBatchBytes)
	if errors.Is(err, inboundemail.ErrTooLarge) {
		return nil, ErrEmailBatchTooLarge
	}
	if errors.Is(err, inboundemail.ErrInvalid) {
		return nil, unreadableCapture("email")
	}
	if err != nil {
		return nil, err
	}
	meta := snapshot.metadata
	capture := EmailCapture{
		Body: raw, LocalCopy: true, EmailStream: meta.EmailStream,
		CaptureMetadata: meta.CaptureMetadata, CaptureMetadataUnavailable: meta.CaptureMetadataUnavailable,
		Tags: snapshot.tags, CaptureTagsUnavailable: meta.CaptureTagsUnavailable,
		Tracking: meta.Tracking, TrackingUnavailable: meta.TrackingUnavailable,
		DeliverySecurity: meta.DeliverySecurity, DeliverySecurityUnavailable: meta.DeliverySecurityUnavailable,
	}
	if meta.BccFromEnvelope {
		if len(meta.Bcc) == 0 {
			return nil, unreadableCapture("email")
		}
		if len(meta.Bcc) > MaxEmailBatchMessages {
			return nil, ErrEmailBatchTooLarge
		}
		capture.BlindCopies = make([]mail.Address, 0, len(meta.Bcc))
		for _, address := range meta.Bcc {
			if address == nil || !utf8.ValidString(address.Name) || strings.ContainsFunc(address.Name, unicode.IsControl) || !utf8.ValidString(address.Address) {
				return nil, unreadableCapture("email")
			}
			parsed, err := mail.ParseAddress(mailaddress.Spec(address.Address))
			if err != nil || parsed.Name != "" || parsed.Address != address.Address {
				return nil, unreadableCapture("email")
			}
			capture.BlindCopies = append(capture.BlindCopies, *address)
		}
	}
	var username *string
	if sourceUsername != "" {
		capture.Source = &EmailCaptureSource{Domain: sourceDomain, Recipients: append([]string(nil), recipients...)}
		username = &sourceUsername
	} else {
		capture.LocalCopyRecipients = append([]string(nil), recipients...)
	}
	if EmailCaptureWeight(capture) > MaxEmailBatchBytes {
		return nil, ErrEmailBatchTooLarge
	}
	prepared, err := prepareEmail(ctx, environmentID, capture, username)
	if err != nil {
		return nil, err
	}
	if prepared == nil {
		return nil, unreadableCapture("email")
	}
	if prepared.messageID != snapshot.messageID {
		return nil, unreadableCapture("email")
	}
	// Original correlation headers remain in MIME, but a manual copy must not
	// mark the originating application's test observation as received.
	prepared.correlationID = ""
	// No callback preparation is run, and no capture-specific push is published.
	return prepared, nil
}

// RecaptureEmail creates a local copy with a new envelope, never a real send.
// Scoped callers must supply their authenticated principal in ctx. Standalone
// callers must already have passed the standalone adapter's authentication.
func RecaptureEmail(ctx context.Context, environmentID, sourceID string, recipients []string, sourceUsername, sourceDomain string) (RecapturedEmail, error) {
	var empty RecapturedEmail
	if sqlDriver != "sqlite" || db == nil {
		return empty, ErrEmailRecaptureUnavailable
	}
	if config.WorkspaceEnabled() != (environmentID != "") {
		return empty, ErrEnvironmentNotFound
	}
	if !validEmailSourceID(sourceID) || !ValidEmailCaptureSource(&EmailCaptureSource{Domain: "local", Recipients: recipients}) ||
		(sourceUsername == "") != (sourceDomain == "") || sourceUsername != "" && (len(sourceUsername) > 256 || !utf8.ValidString(sourceUsername) ||
		stringsContainControl(sourceUsername) || !ValidEmailSourceDomain(sourceDomain)) {
		return empty, ErrInvalidEmailRecapture
	}
	recipients = append([]string(nil), recipients...)
	select {
	case emailRecaptureSlots <- struct{}{}:
		defer func() { <-emailRecaptureSlots }()
	case <-ctx.Done():
		return empty, ctx.Err()
	default:
		return empty, ErrEmailRecaptureUnavailable
	}
	// Do not inspect source content for an untrusted or already revoked caller.
	if environmentID != "" {
		if err := withEnvironmentWrite(ctx, environmentID, emailRecaptureLock); err != nil {
			return empty, err
		}
	}
	snapshot, outcome := readEmailRecaptureSnapshot(ctx, db, environmentID, sourceID, sourceUsername, sourceDomain)
	var prepared *preparedEmail
	if outcome == nil {
		prepared, outcome = prepareLocalEmailCopy(ctx, environmentID, snapshot, recipients, sourceUsername, sourceDomain)
	}
	if err := commitEmailRecapture(ctx, environmentID, sourceID, sourceUsername, sourceDomain, snapshot, prepared, outcome); err != nil {
		return empty, err
	}
	markDatabaseAction()
	if environmentID != "" {
		scopedevents.Notify(environmentID)
	}
	return RecapturedEmail{ID: prepared.id, MessageID: prepared.messageID}, nil
}

func commitEmailRecapture(ctx context.Context, environmentID, sourceID, sourceUsername, sourceDomain string, snapshot emailRecaptureSnapshot, prepared *preparedEmail, outcome error) error {
	write := func(ctx context.Context, tx *sql.Tx) error {
		if err := emailRecaptureLock(ctx, tx); err != nil {
			return err
		}
		if outcome != nil {
			return nil
		}
		current, err := readEmailRecaptureSnapshot(ctx, tx, environmentID, sourceID, sourceUsername, sourceDomain)
		if err != nil {
			if errors.Is(err, ErrRecordNotFound) {
				outcome = ErrRecordNotFound
			} else {
				outcome = ErrEmailRecaptureChanged
			}
			return nil
		}
		if !sameEmailRecaptureSnapshot(snapshot, current) {
			outcome = ErrEmailRecaptureChanged
			return nil
		}
		if err := insertPreparedEmail(ctx, tx, environmentID, prepared); err != nil {
			return err
		}
		// A trigger can change the source during insertion even though external
		// SQLite writers are excluded. Never commit such a partial copy.
		current, err = readEmailRecaptureSnapshot(ctx, tx, environmentID, sourceID, sourceUsername, sourceDomain)
		if err != nil || !sameEmailRecaptureSnapshot(snapshot, current) {
			if environmentID != "" {
				if authErr := checkEnvironmentWriter(ctx, tx, environmentID); authErr != nil {
					return authErr
				}
			}
			if errors.Is(err, ErrRecordNotFound) {
				return ErrRecordNotFound
			}
			return ErrEmailRecaptureChanged
		}
		return nil
	}
	var err error
	if environmentID != "" {
		err = withEnvironmentWrite(ctx, environmentID, write)
	} else {
		var tx *sql.Tx
		tx, err = db.BeginTx(ctx, nil)
		if err == nil {
			defer func() { _ = tx.Rollback() }()
			err = write(ctx, tx)
			if err == nil && outcome == nil {
				err = tx.Commit()
			}
		}
	}
	if err != nil {
		return err
	}
	return outcome
}

func stringsContainControl(value string) bool {
	for _, r := range value {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}
