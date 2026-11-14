package postmark

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/google/uuid"
)

func outboundDate(value string) (time.Time, error) {
	// Go's parser silently truncates longer fractions; reject them so a
	// sub-nanosecond lower bound cannot include an earlier capture.
	if start := strings.IndexAny(value, ".,"); start >= 0 {
		end := start + 1
		for end < len(value) && value[end] >= '0' && value[end] <= '9' {
			end++
		}
		if end-start-1 > 9 {
			return time.Time{}, errors.New("invalid date")
		}
	}
	if parsed, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return parsed, nil
	}
	location, err := time.LoadLocation("America/New_York")
	if err != nil {
		return time.Time{}, err
	}
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02"} {
		if parsed, err := time.ParseInLocation(layout, value, location); err == nil {
			return parsed, nil
		}
	}
	return time.Time{}, errors.New("invalid date")
}

func parseOutboundSearch(raw string) (storage.EmailClientSearch, error) {
	invalid := errors.New("invalid search parameters")
	filter := storage.EmailClientSearch{Count: 100}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return filter, invalid
	}
	seen := make(map[string]bool)
	for key, entries := range values {
		name := strings.ToLower(key)
		if seen[name] || len(entries) != 1 || len(entries[0]) > 1024 || !validText(entries[0]) {
			return filter, invalid
		}
		seen[name] = true
		value := entries[0]
		switch name {
		case "count":
			filter.Count, err = strconv.Atoi(value)
		case "offset":
			filter.Offset, err = strconv.Atoi(value)
		case "recipient":
			filter.Recipient = value
		case "fromemail":
			filter.Sender = value
		case "subject":
			filter.Subject = value
		case "tag":
			filter.Tag = value
		case "status":
			switch strings.ToLower(value) {
			case "", "sent", "processed":
			case "queued":
				filter.Empty = true
			default:
				return filter, invalid
			}
		case "messagestream":
			if value != "" && value != "outbound" {
				filter.Empty = true
			}
		case "fromdate", "todate":
			var date time.Time
			date, err = outboundDate(value)
			if name == "fromdate" {
				filter.FromDate = &date
			} else {
				filter.ToDate = &date
			}
		default:
			if !strings.HasPrefix(name, "metadata_") || len(key) == len("metadata_") || filter.MetadataKey != "" || len(key) > 256 || !validText(key) {
				return filter, invalid
			}
			filter.MetadataKey, filter.MetadataValue = key[len("metadata_"):], value
		}
		if err != nil {
			return filter, invalid
		}
	}
	if filter.Count < 1 || filter.Count > 500 || filter.Offset < 0 || filter.Offset > 10000-filter.Count || filter.FromDate != nil && filter.ToDate != nil && filter.FromDate.After(*filter.ToDate) {
		return filter, invalid
	}
	return filter, nil
}

// ListOutboundMessages searches only captures made by this local adapter.
func ListOutboundMessages(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	token, err := readCredential(r)
	if err != nil {
		status := http.StatusUnauthorized
		if config.WorkspaceEnabled() {
			status, _ = serviceauth.CaptureError(err)
		}
		reject(w, status, 10, "Invalid service credential or environment")
		return
	}
	filter, err := parseOutboundSearch(r.URL.RawQuery)
	if err != nil {
		reject(w, http.StatusBadRequest, 300, "Invalid search parameters")
		return
	}
	select {
	case outboundReadSlots <- struct{}{}:
		defer func() { <-outboundReadSlots }()
	default:
		w.Header().Set("Retry-After", "1")
		reject(w, http.StatusServiceUnavailable, 101, "Message read is busy; retry")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	r = r.WithContext(ctx)
	stopped := func() bool {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			w.Header().Set("Retry-After", "1")
			reject(w, http.StatusServiceUnavailable, 101, "Message search timed out; retry")
			return true
		}
		return ctx.Err() != nil
	}
	refs, total, readErr := storage.SearchEmailClientRefs(ctx, token.EnvironmentID, "postmark", filter)
	messages := make([]outboundSummary, 0, len(refs))
	if readErr == nil {
		for _, ref := range refs {
			id, ok := strings.CutSuffix(ref.MessageID, "@devlab.invalid")
			parsed, parseErr := uuid.Parse(id)
			if !ok || parseErr != nil || parsed.String() != id {
				readErr = errors.New("unreadable message ID")
				break
			}
			message, err := storage.ReadMessageContext(ctx, ref.ID)
			if err != nil || message.MessageID != ref.MessageID || message.Username != "postmark" {
				readErr = errors.New("unreadable message")
				break
			}
			messages = append(messages, summarizeOutbound(message, id))
		}
	}
	if stopped() {
		return
	}
	current, authErr := readCredential(r)
	if stopped() {
		return
	}
	if authErr != nil || current.ID != token.ID || current.EnvironmentID != token.EnvironmentID {
		reject(w, http.StatusNotFound, 300, "Messages not found")
		return
	}
	owned, ownershipErr := storage.EmailClientRefsStillOwned(ctx, token.EnvironmentID, "postmark", refs)
	current, authErr = readCredential(r)
	if stopped() {
		return
	}
	if authErr != nil || current.ID != token.ID || current.EnvironmentID != token.EnvironmentID || !owned && ownershipErr == nil {
		reject(w, http.StatusNotFound, 300, "Messages not found")
		return
	}
	if errors.Is(readErr, storage.ErrEmailClientPageTooLarge) {
		reject(w, http.StatusRequestEntityTooLarge, 300, "Message page is too large; use a smaller count")
		return
	}
	if readErr != nil || ownershipErr != nil {
		reject(w, http.StatusInternalServerError, 101, "Unable to read messages")
		return
	}
	respond(w, http.StatusOK, struct {
		TotalCount int
		Messages   []outboundSummary
	}{total, messages})
}
