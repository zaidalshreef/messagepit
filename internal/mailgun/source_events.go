package mailgun

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

const sourceUsername = "mailgun"

// Parsing captured content and event metadata can amplify memory consumption.
var sourceReadSlots = make(chan struct{}, 4)

func sourceReadCredential(r *http.Request) (storage.ServiceToken, error) {
	if len(r.Header.Values("Authorization")) > 1 {
		return storage.ServiceToken{}, serviceauth.ErrUnauthorized
	}
	if config.WorkspaceEnabled() {
		return serviceauth.BasicRead(r, "api")
	}
	if config.SendGridAPIKey != "" {
		username, password, ok := r.BasicAuth()
		if !ok || username != "api" || subtle.ConstantTimeCompare([]byte(password), []byte(config.SendGridAPIKey)) != 1 {
			return storage.ServiceToken{}, serviceauth.ErrUnauthorized
		}
	}
	return storage.ServiceToken{}, nil
}

func withSourceRead(w http.ResponseWriter, r *http.Request, read func(*http.Request, storage.ServiceToken, string)) {
	withSourceAccess(w, r, sourceReadCredential, "message read is busy; retry", read)
}

func withSourceAccess(w http.ResponseWriter, r *http.Request, credential func(*http.Request) (storage.ServiceToken, error), busy string, read func(*http.Request, storage.ServiceToken, string)) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-MIM-DevLab-Simulation", "true")
	token, err := credential(r)
	if err != nil {
		status, message := http.StatusUnauthorized, "invalid service credential"
		if config.WorkspaceEnabled() {
			status, message = serviceauth.CaptureError(err)
		}
		jsonError(w, status, message)
		return
	}
	domain, valid := normalizeSourceDomain(mux.Vars(r)["domain"])
	if !valid {
		jsonError(w, http.StatusBadRequest, "invalid source domain")
		return
	}
	select {
	case sourceReadSlots <- struct{}{}:
		defer func() { <-sourceReadSlots }()
	default:
		w.Header().Set("Retry-After", "1")
		jsonError(w, http.StatusServiceUnavailable, busy)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	read(r.WithContext(ctx), token, domain)
}

func sourceReadStopped(w http.ResponseWriter, r *http.Request) bool {
	if errors.Is(r.Context().Err(), context.DeadlineExceeded) {
		w.Header().Set("Retry-After", "1")
		jsonError(w, http.StatusServiceUnavailable, "message read timed out; retry")
		return true
	}
	return r.Context().Err() != nil
}

func sourceReadAuthorized(r *http.Request, original storage.ServiceToken) bool {
	current, err := sourceReadCredential(r)
	return err == nil && current.ID == original.ID && current.EnvironmentID == original.EnvironmentID
}

type sourceCursor struct {
	ID    string `json:"i"`
	Index int    `json:"n"`
}

func encodeSourceCursor(id string, index int) string {
	data, _ := json.Marshal(sourceCursor{ID: id, Index: index})
	return base64.RawURLEncoding.EncodeToString(data)
}

type sourceEventFilter struct {
	messageID, afterID string
	afterIndex, limit  int
}

func parseSourceEventFilter(raw string) (sourceEventFilter, error) {
	invalid := errors.New("invalid event filters")
	filter := sourceEventFilter{afterIndex: -1, limit: 100}
	if len(raw) > 8192 {
		return filter, invalid
	}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return filter, invalid
	}
	seen := make(map[string]bool)
	for key, entries := range values {
		name := strings.ToLower(key)
		if seen[name] || len(entries) != 1 || !utf8.ValidString(entries[0]) {
			return filter, invalid
		}
		seen[name] = true
		value := entries[0]
		switch name {
		case "event":
			if value != "accepted" {
				return filter, invalid
			}
		case "message-id":
			if len(value) > 2050 || !validHeader(value) {
				return filter, invalid
			}
			if strings.HasPrefix(value, "<") && strings.HasSuffix(value, ">") {
				value = value[1 : len(value)-1]
			}
			if value == "" || strings.ContainsAny(value, "<>\t ") {
				return filter, invalid
			}
			filter.messageID = value
		case "limit":
			filter.limit, err = strconv.Atoi(value)
			if err != nil || filter.limit < 1 || filter.limit > 300 {
				return filter, invalid
			}
		case "cursor":
			if len(value) == 0 || len(value) > 256 {
				return filter, invalid
			}
			decoded, decodeErr := base64.RawURLEncoding.DecodeString(value)
			var cursor sourceCursor
			if decodeErr != nil || json.Unmarshal(decoded, &cursor) != nil || encodeSourceCursor(cursor.ID, cursor.Index) != value {
				return filter, invalid
			}
			filter.afterID, filter.afterIndex = cursor.ID, cursor.Index
		default:
			return filter, invalid
		}
	}
	return filter, nil
}

// ListSourceEvents exposes only locally captured recipient associations.
func ListSourceEvents(w http.ResponseWriter, r *http.Request) {
	withSourceRead(w, r, func(r *http.Request, token storage.ServiceToken, domain string) {
		filter, err := parseSourceEventFilter(r.URL.RawQuery)
		if err != nil {
			jsonError(w, http.StatusBadRequest, "invalid event filters")
			return
		}
		list := func() ([]storage.EmailSourceEvent, error) {
			return storage.ListEmailSourceEvents(r.Context(), token.EnvironmentID, sourceUsername, domain, filter.messageID, filter.afterID, filter.afterIndex, filter.limit+1)
		}
		items, readErr := list()
		if sourceReadStopped(w, r) {
			return
		}
		if !sourceReadAuthorized(r, token) {
			jsonError(w, http.StatusNotFound, "messages not found")
			return
		}
		var again []storage.EmailSourceEvent
		var verifyErr error
		if readErr == nil {
			again, verifyErr = list()
		}
		if sourceReadStopped(w, r) {
			return
		}
		if !sourceReadAuthorized(r, token) {
			jsonError(w, http.StatusNotFound, "messages not found")
			return
		}
		if errors.Is(readErr, storage.ErrInvalidCapturePage) {
			jsonError(w, http.StatusBadRequest, "invalid event filters")
			return
		}
		if errors.Is(readErr, storage.ErrEmailClientPageTooLarge) || errors.Is(verifyErr, storage.ErrEmailClientPageTooLarge) {
			jsonError(w, http.StatusRequestEntityTooLarge, "event page too large; reduce limit")
			return
		}
		if readErr != nil || verifyErr != nil {
			jsonError(w, http.StatusInternalServerError, "unable to read events")
			return
		}
		if !reflect.DeepEqual(items, again) {
			jsonError(w, http.StatusConflict, "events changed; retry")
			return
		}
		next := ""
		if len(items) > filter.limit {
			last := items[filter.limit-1]
			next = encodeSourceCursor(last.RecordID, last.RecipientIndex)
			items = items[:filter.limit]
		}
		output := make([]map[string]any, 0, len(items))
		for _, item := range items {
			output = append(output, map[string]any{
				"id": encodeSourceCursor(item.RecordID, item.RecipientIndex), "event": "accepted", "recipient": item.Recipient,
				"timestamp": float64(item.CapturedAt) / 1000,
				"domain":    map[string]string{"name": domain},
				"message":   map[string]any{"headers": map[string]string{"message-id": item.MessageID}},
				"storage":   map[string]string{"key": item.RecordID},
			})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(struct {
			Items  []map[string]any  `json:"items"`
			Paging map[string]string `json:"paging"`
			Next   string            `json:"DevLabNextCursor,omitempty"`
		}{Items: output, Paging: map[string]string{}, Next: next})
	})
}

func sourceNotFound(w http.ResponseWriter) { jsonError(w, http.StatusNotFound, "message not found") }

func sourceInternalError(w http.ResponseWriter, what string) {
	jsonError(w, http.StatusInternalServerError, fmt.Sprintf("unable to read %s", what))
}
