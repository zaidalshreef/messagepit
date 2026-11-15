package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/coreydaley/messagepit/internal/scopedevents"
)

// ErrSMSMediaConflict means the capture changed or an incoming callback is pending.
var ErrSMSMediaConflict = errors.New("SMS media changed or callback is pending")

// DeleteTwilioSMSMedia removes one captured reference while preserving other IDs.
// The snapshot must come from GetSMSContext. The caller computes the pre-deletion
// segment estimate from that same snapshot; it remains a local estimate.
func DeleteTwilioSMSMedia(ctx context.Context, token ServiceToken, account string, snapshot SMSMessage, ordinal, segments int) error {
	if !snapshot.mediaSnapshotValid || snapshot.ID == "" || snapshot.ID != snapshot.mediaSnapshotID || snapshot.AccountSID != account {
		return ErrRecordNotFound
	}
	if segments < 1 {
		return errors.New("invalid segment count")
	}
	media, err := decodeSMSMedia(snapshot.mediaURLsSnapshot)
	if err != nil {
		return err
	}
	ordinals, err := decodeSMSMediaOrdinals(snapshot.mediaOrdinalsSnapshot, len(media))
	if err != nil {
		return err
	}
	types, err := decodeDeclaredSMSMediaTypes(snapshot.mediaTypesSnapshot, snapshot.Direction, len(media))
	if err != nil {
		return err
	}
	if !slices.Equal(media, snapshot.MediaURLs) || !slices.Equal(ordinals, snapshot.MediaOrdinals) || !slices.Equal(types, snapshot.DeclaredMediaContentTypes) {
		return ErrSMSMediaConflict
	}
	index := -1
	for i, n := range ordinals {
		if n == ordinal {
			index = i
			break
		}
	}
	if index < 0 {
		return ErrRecordNotFound
	}
	keptMedia := make([]string, 0, len(media)-1)
	keptOrdinals := make([]int, 0, len(ordinals)-1)
	keptTypes := make([]string, 0, len(types))
	for i := range media {
		if i == index {
			continue
		}
		keptMedia = append(keptMedia, media[i])
		keptOrdinals = append(keptOrdinals, ordinals[i])
		if len(types) != 0 {
			keptTypes = append(keptTypes, types[i])
		}
	}
	newMedia, err := json.Marshal(keptMedia)
	if err != nil {
		return err
	}
	newOrdinals, err := json.Marshal(keptOrdinals)
	if err != nil {
		return err
	}
	newTypes, err := json.Marshal(keptTypes)
	if err != nil {
		return err
	}
	predicate, args := twilioSMSPredicate(token, account, snapshot.ID)
	callbackGuard := fmt.Sprintf(` AND (m.Direction <> 'inbound' OR NOT EXISTS (SELECT 1 FROM %s j WHERE j.RecordID = m.ID))`, tenant("sms_callback_jobs"))
	if sqlDriver == "rqlite" {
		// Workspace inbound simulations are unavailable on rqlite, which does
		// not have the scoped callback table. Fail closed on inbound rows.
		callbackGuard = ` AND m.Direction = 'outbound'`
	}
	query := fmt.Sprintf(`UPDATE %s AS m SET MediaURLs = ?, DeclaredMediaContentTypes = ?, MediaOrdinals = ?, OriginalSegments = CASE WHEN OriginalSegments = 0 THEN ? ELSE OriginalSegments END WHERE %s AND m.MediaURLs = ? AND m.DeclaredMediaContentTypes = ? AND m.MediaOrdinals = ? AND m.Body = ? AND m.Direction = ? AND m.ForcedMMS = ? AND m.OriginalSegments = ?`, tenant("sms_mailbox"), predicate) + callbackGuard
	forced := 0
	if snapshot.ForcedMMS {
		forced = 1
	}
	values := []any{string(newMedia), string(newTypes), string(newOrdinals), segments}
	values = append(values, args...)
	values = append(values, snapshot.mediaURLsSnapshot, snapshot.mediaTypesSnapshot, snapshot.mediaOrdinalsSnapshot, snapshot.Body, snapshot.Direction, forced, snapshot.OriginalSegments)
	result, err := db.ExecContext(ctx, query, values...)
	if err != nil {
		return preferContextError(ctx, err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		// Do not disclose the existence or state of a capture after access changed.
		var authorized int
		query = fmt.Sprintf(`SELECT EXISTS(SELECT 1 FROM %s AS m WHERE %s)`, tenant("sms_mailbox"), predicate)
		if err := db.QueryRowContext(ctx, query, args...).Scan(&authorized); err != nil {
			return preferContextError(ctx, err)
		}
		if authorized == 0 {
			return ErrRecordNotFound
		}
		return ErrSMSMediaConflict
	}
	if token.EnvironmentID == "" {
		broadcast("sms_update", struct {
			ID           string
			MediaChanged bool
		}{ID: snapshot.ID, MediaChanged: true})
		markDatabaseAction()
	} else {
		scopedevents.Notify(token.EnvironmentID)
	}
	return nil
}
