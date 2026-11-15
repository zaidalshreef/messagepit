package postmark

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/mailaddress"
	"github.com/coreydaley/messagepit/internal/qa"
	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
	"github.com/gorilla/mux"
)

const (
	maxSuppressionRequestBytes = 64 << 10
	maxProviderSuppressions    = 50
)

type suppressionEntry struct {
	EmailAddress      string
	SuppressionReason string
	Origin            string
	CreatedAt         string
}

type suppressionStatus struct {
	EmailAddress string
	Status       string
	Message      *string
}

func clientAccessStopped(w http.ResponseWriter, r *http.Request) bool {
	if errors.Is(r.Context().Err(), context.DeadlineExceeded) {
		w.Header().Set("Retry-After", "1")
		reject(w, http.StatusServiceUnavailable, 101, "Local client management timed out; retry")
		return true
	}
	return r.Context().Err() != nil
}

// withScopedClientAccess authenticates before exposing scope or state. Writers
// also carry their principal into the storage transaction for a final check.
func withScopedClientAccess(w http.ResponseWriter, r *http.Request, write bool, handle func(storage.ServiceToken, *http.Request)) {
	if clientAccessStopped(w, r) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if !validTokenHeaders(r.Header.Values(tokenHeader)) {
		reject(w, http.StatusUnauthorized, 10, "Invalid service credential or environment")
		return
	}
	var token storage.ServiceToken
	var err error
	if write && config.WorkspaceEnabled() {
		token, err = serviceauth.Header(r, tokenHeader)
	} else {
		token, err = readCredential(r)
	}
	if err != nil {
		status := http.StatusUnauthorized
		if config.WorkspaceEnabled() {
			status, _ = serviceauth.CaptureError(err)
		}
		reject(w, status, 10, "Invalid service credential or environment")
		return
	}
	if !config.WorkspaceEnabled() {
		reject(w, http.StatusNotImplemented, 101, "Local client management is unavailable in standalone mode")
		return
	}
	values := r.Header.Values(tokenHeader)
	if write && len(values) == 1 && strings.EqualFold(values[0], testToken) {
		reject(w, http.StatusUnprocessableEntity, 300, "The test token cannot change local settings")
		return
	}
	select {
	case outboundReadSlots <- struct{}{}:
		defer func() { <-outboundReadSlots }()
	default:
		w.Header().Set("Retry-After", "1")
		reject(w, http.StatusServiceUnavailable, 101, "Local client management is busy; retry")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if write {
		if config.OpenWorkspace {
			ctx = websession.WithPrincipal(ctx, websession.Principal{Issuer: websession.OpenIssuer, Subject: "open-workspace", Admin: true})
		} else {
			ctx = websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: token.ID, EnvironmentID: token.EnvironmentID, Role: token.Role})
		}
	}
	handle(token, r.WithContext(ctx))
}

type suppressionFilter struct {
	count, offset int
	emailKey      string
	noMatches     bool
	from, until   time.Time
}

func parseSuppressionQuery(raw string) (suppressionFilter, error) {
	filter := suppressionFilter{count: storage.MaxEmailSuppressionsPerEnvironment}
	invalid := errors.New("invalid suppression query")
	values, err := url.ParseQuery(raw)
	if err != nil {
		return filter, invalid
	}
	seen := make(map[string]bool)
	for key, entries := range values {
		name := strings.ToLower(key)
		if seen[name] || len(entries) != 1 || len(entries[0]) > 254 || !validText(entries[0]) {
			return filter, invalid
		}
		seen[name] = true
		value := entries[0]
		switch name {
		case "count":
			filter.count, err = strconv.Atoi(value)
		case "offset":
			filter.offset, err = strconv.Atoi(value)
		case "suppressionreason":
			switch strings.ToLower(value) {
			case "", "manualsuppression":
			case "hardbounce", "spamcomplaint":
				filter.noMatches = true
			default:
				return filter, invalid
			}
		case "origin":
			switch strings.ToLower(value) {
			case "", "customer":
			case "recipient", "admin":
				filter.noMatches = true
			default:
				return filter, invalid
			}
		case "emailaddress":
			if value != "" {
				address, parseErr := mail.ParseAddress(value)
				if parseErr != nil || address.Name != "" || !strings.Contains(address.Address, "@") {
					filter.noMatches = true
				} else {
					filter.emailKey = mailaddress.Key(address.Address)
				}
			}
		case "fromdate", "todate":
			var day time.Time
			day, err = time.Parse("2006-01-02", value)
			if name == "fromdate" {
				filter.from = day
			} else {
				filter.until = day.AddDate(0, 0, 1)
			}
		default:
			return filter, invalid
		}
		if err != nil {
			return filter, invalid
		}
	}
	if filter.count < 1 || filter.count > storage.MaxEmailSuppressionsPerEnvironment || filter.offset < 0 || filter.offset > storage.MaxEmailSuppressionsPerEnvironment || !filter.from.IsZero() && !filter.until.IsZero() && !filter.from.Before(filter.until) {
		return filter, invalid
	}
	return filter, nil
}

// ListSuppressions returns the selected stream's local manual suppression list.
func ListSuppressions(w http.ResponseWriter, r *http.Request) {
	withScopedClientAccess(w, r, false, func(token storage.ServiceToken, r *http.Request) {
		filter, err := parseSuppressionQuery(r.URL.RawQuery)
		if err != nil {
			reject(w, http.StatusUnprocessableEntity, 300, "Invalid or unsupported suppression query")
			return
		}
		items, err := storage.ListEmailStreamSuppressions(r.Context(), token.EnvironmentID, mux.Vars(r)["stream"])
		current, authErr := readCredential(r)
		if clientAccessStopped(w, r) {
			return
		}
		if authErr != nil || current.ID != token.ID || current.EnvironmentID != token.EnvironmentID {
			status, _ := serviceauth.CaptureError(serviceauth.ErrUnauthorized)
			reject(w, status, 10, "Invalid service credential or environment")
			return
		}
		if err != nil {
			if errors.Is(err, storage.ErrEmailStreamNotFound) {
				reject(w, http.StatusUnprocessableEntity, 1235, errUnavailableStream.Error())
			} else if errors.Is(err, storage.ErrEmailSuppressionsUnavailable) {
				reject(w, http.StatusNotImplemented, 101, "Suppression store is unavailable")
			} else {
				reject(w, http.StatusInternalServerError, 101, "Unable to list suppressions")
			}
			return
		}
		filtered := make([]suppressionEntry, 0)
		for _, item := range items {
			if filter.noMatches || !filter.from.IsZero() && item.CreatedAt.Before(filter.from) || !filter.until.IsZero() && !item.CreatedAt.Before(filter.until) {
				continue
			}
			if filter.emailKey != "" {
				address, parseErr := mail.ParseAddress(item.Email)
				if parseErr != nil || mailaddress.Key(address.Address) != filter.emailKey {
					continue
				}
			}
			filtered = append(filtered, suppressionEntry{EmailAddress: item.Email, SuppressionReason: "ManualSuppression", Origin: "Customer", CreatedAt: item.CreatedAt.UTC().Format(time.RFC3339Nano)})
		}
		start := min(filter.offset, len(filtered))
		end := min(start+filter.count, len(filtered))
		respond(w, http.StatusOK, struct{ Suppressions []suppressionEntry }{filtered[start:end]})
	})
}

// CreateSuppressions adds manual local suppressions for a stream.
func CreateSuppressions(w http.ResponseWriter, r *http.Request) { changeSuppressions(w, r, false) }

// DeleteSuppressions removes manual local suppressions for a stream.
func DeleteSuppressions(w http.ResponseWriter, r *http.Request) { changeSuppressions(w, r, true) }

func changeSuppressions(w http.ResponseWriter, r *http.Request, remove bool) {
	withScopedClientAccess(w, r, true, func(token storage.ServiceToken, r *http.Request) {
		mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mediaType != "application/json" {
			reject(w, http.StatusUnsupportedMediaType, 403, "Content-Type must be application/json")
			return
		}
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxSuppressionRequestBytes))
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				reject(w, http.StatusRequestEntityTooLarge, 300, "Request body too large")
			} else if !clientAccessStopped(w, r) {
				reject(w, http.StatusBadRequest, 402, "Unable to read request")
			}
			return
		}
		if qa.ValidateStrictJSON(r.Context(), data, maxSuppressionRequestBytes) != nil || !uniqueJSONFields(data) {
			if !clientAccessStopped(w, r) {
				reject(w, http.StatusUnprocessableEntity, 402, "Invalid JSON")
			}
			return
		}
		var input *struct {
			Suppressions []struct{ EmailAddress string }
		}
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&input) != nil || input == nil || len(input.Suppressions) < 1 || len(input.Suppressions) > maxProviderSuppressions {
			reject(w, http.StatusUnprocessableEntity, 300, "A list of 1 to 50 suppressions is required")
			return
		}
		emails := make([]string, len(input.Suppressions))
		for i, item := range input.Suppressions {
			emails[i] = item.EmailAddress
		}
		changes, err := storage.ChangeEmailStreamSuppressions(r.Context(), token.EnvironmentID, mux.Vars(r)["stream"], emails, remove)
		if clientAccessStopped(w, r) {
			return
		}
		if err != nil {
			switch {
			case errors.Is(err, storage.ErrEnvironmentNotFound), errors.Is(err, storage.ErrInvalidToken):
				status, _ := serviceauth.CaptureError(serviceauth.ErrUnauthorized)
				reject(w, status, 10, "Invalid service credential or environment")
			case errors.Is(err, storage.ErrEmailStreamNotFound):
				reject(w, http.StatusUnprocessableEntity, 1235, errUnavailableStream.Error())
			case errors.Is(err, storage.ErrEmailSuppressionLimit):
				reject(w, http.StatusUnprocessableEntity, 300, "Suppression limit reached")
			case errors.Is(err, storage.ErrInvalidEmailSuppressionChanges):
				reject(w, http.StatusUnprocessableEntity, 300, "Invalid suppression changes")
			case errors.Is(err, storage.ErrEmailSuppressionsUnavailable):
				reject(w, http.StatusNotImplemented, 101, "Suppression store is unavailable")
			default:
				reject(w, http.StatusInternalServerError, 101, "Unable to change suppressions")
			}
			return
		}
		results := make([]suppressionStatus, len(changes))
		for i, change := range changes {
			results[i] = suppressionStatus{EmailAddress: change.Email, Status: "Suppressed"}
			if remove {
				results[i].Status = "Deleted"
			}
			if !change.Valid {
				message := "An invalid email address was provided."
				results[i].Status, results[i].Message = "Failed", &message
			}
		}
		respond(w, http.StatusOK, struct{ Suppressions []suppressionStatus }{results})
	})
}
