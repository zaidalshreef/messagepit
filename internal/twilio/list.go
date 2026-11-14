package twilio

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

type smsListOptions struct {
	from, to, cursor  string
	page, size, start int
	dates             smsListDates
}

func validListValue(value string, max int) bool {
	return value != "" && len(value) <= max && utf8.ValidString(value) && !strings.ContainsFunc(value, unicode.IsControl)
}

func parseSMSListOptions(rawQuery string) (smsListOptions, error) {
	invalid := errors.New("invalid message list parameters")
	values, err := url.ParseQuery(rawQuery)
	if err != nil {
		return smsListOptions{}, invalid
	}
	for key, value := range values {
		if len(value) != 1 || (key != "From" && key != "To" && key != "PageSize" && key != "Page" && key != "PageToken" && key != "DateSent" && key != "DateSent<" && key != "DateSent>") {
			return smsListOptions{}, invalid
		}
	}
	options := smsListOptions{size: 50}
	options.dates, err = parseSMSListDates(values)
	if err != nil {
		return smsListOptions{}, invalid
	}
	for key, target := range map[string]*string{"From": &options.from, "To": &options.to} {
		if values.Has(key) {
			*target = values.Get(key)
			if !validListValue(*target, 512) {
				return smsListOptions{}, invalid
			}
		}
	}
	if values.Has("PageSize") {
		options.size, err = strconv.Atoi(values.Get("PageSize"))
		if err != nil || options.size < 1 || options.size > 1000 {
			return smsListOptions{}, invalid
		}
	}
	if values.Has("Page") {
		options.page, err = strconv.Atoi(values.Get("Page"))
		if err != nil || options.page < 0 || options.page > 1_000_000 {
			return smsListOptions{}, invalid
		}
	}
	if values.Has("PageToken") {
		parts := strings.SplitN(values.Get("PageToken"), ".", 4)
		if len(parts) != 4 || len(values.Get("PageToken")) > 1200 {
			return smsListOptions{}, invalid
		}
		page, e1 := strconv.Atoi(parts[0])
		start, e2 := strconv.Atoi(parts[1])
		size, e3 := strconv.Atoi(parts[2])
		minimumStart := page
		if len(options.dates.values()) != 0 {
			minimumStart = 0 // A bounded date scan can return an empty page with a continuation.
		}
		if e1 != nil || e2 != nil || e3 != nil || page < 1 || page > 1_000_000 || size < 1 || size > 1000 || start < minimumStart || start > page*size || parts[3] == "" || values.Has("Page") && page != options.page || values.Has("PageSize") && size != options.size {
			return smsListOptions{}, invalid
		}
		options.page, options.start, options.size, options.cursor = page, start, size, parts[3]
	} else if options.page != 0 {
		return smsListOptions{}, invalid
	}
	return options, nil
}

func smsListURI(path string, options smsListOptions, token string) string {
	query := url.Values{"PageSize": {strconv.Itoa(options.size)}, "Page": {strconv.Itoa(options.page)}}
	if options.from != "" {
		query.Set("From", options.from)
	}
	if options.to != "" {
		query.Set("To", options.to)
	}
	for key, value := range options.dates.values() {
		query[key] = value
	}
	if token != "" {
		query.Set("PageToken", token)
	}
	return (&url.URL{Path: path, RawQuery: query.Encode()}).String()
}

func currentSMSListAccess(ctx context.Context, token storage.ServiceToken) bool {
	if token.EnvironmentID == "" {
		return !config.WorkspaceEnabled()
	}
	if _, err := storage.GetProjectEnvironment(ctx, token.EnvironmentID); err != nil {
		return false
	}
	if config.OpenWorkspace {
		return token.ID == ""
	}
	if !config.SharedAuthEnabled() || token.ID == "" {
		return false
	}
	active, err := storage.ActiveServiceToken(ctx, token.ID)
	return err == nil && active.EnvironmentID == token.EnvironmentID && active.Role.Allows(access.ReadMessages)
}

// ListMessages returns a bounded, forward-paginated view of captured SMS messages.
func ListMessages(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	account := mux.Vars(r)["AccountSid"]
	var token storage.ServiceToken
	if config.WorkspaceEnabled() {
		var err error
		token, err = serviceauth.BasicRead(r, account)
		if err != nil {
			status, message := serviceauth.CaptureError(err)
			httpError(w, status, message)
			return
		}
	} else if config.TwilioAuthToken != "" {
		username, password, ok := r.BasicAuth()
		if !ok || username != account || subtle.ConstantTimeCompare([]byte(password), []byte(config.TwilioAuthToken)) != 1 {
			httpError(w, http.StatusForbidden, "invalid credentials")
			return
		}
	}
	if !validListValue(account, 256) {
		httpError(w, http.StatusBadRequest, "invalid account")
		return
	}
	options, err := parseSMSListOptions(r.URL.RawQuery)
	if err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	now := time.Now()
	filterKey := options.dates.values().Encode()
	var match func(storage.SMSMessage) bool
	if filterKey != "" {
		match = func(message storage.SMSMessage) bool { return options.dates.matches(message, now) }
	}
	page, err := storage.ListTwilioSMSPage(r.Context(), token.EnvironmentID, account, options.from, options.to, options.cursor, filterKey, match, options.size)
	if !currentSMSListAccess(r.Context(), token) {
		twilioError(w, http.StatusNotFound, 20404, "The requested resource was not found")
		return
	}
	if r.Context().Err() != nil {
		return
	}
	if errors.Is(err, storage.ErrInvalidCapturePage) {
		httpError(w, http.StatusBadRequest, "invalid message page")
		return
	}
	if errors.Is(err, storage.ErrSMSListTooLarge) {
		httpError(w, http.StatusRequestEntityTooLarge, "message is too large for a list page")
		return
	}
	if err != nil {
		httpError(w, http.StatusInternalServerError, "unable to read messages")
		return
	}
	owned, err := storage.TwilioSMSPageStillOwned(r.Context(), token.EnvironmentID, account, page.Scanned)
	if !currentSMSListAccess(r.Context(), token) || !owned && err == nil {
		twilioError(w, http.StatusNotFound, 20404, "The requested resource was not found")
		return
	}
	if err != nil {
		httpError(w, http.StatusInternalServerError, "unable to read messages")
		return
	}
	if r.Context().Err() != nil {
		return
	}
	messages := make([]twilioMessageResponse, 0, len(page.Messages))
	for _, item := range page.Messages {
		messages = append(messages, capturedMessageResponse(item, account, now))
	}
	var next *string
	if page.NextCursor != "" {
		if options.page == 1_000_000 {
			httpError(w, http.StatusServiceUnavailable, "message list limit reached")
			return
		}
		nextOptions := options
		nextOptions.page++
		nextOptions.start += len(messages)
		token := fmt.Sprintf("%d.%d.%d.%s", nextOptions.page, nextOptions.start, nextOptions.size, page.NextCursor)
		value := smsListURI(r.URL.Path, nextOptions, token)
		next = &value
	}
	first := options
	first.page, first.start = 0, 0
	currentToken := r.URL.Query().Get("PageToken")
	end := options.start + len(messages) - 1
	w.Header().Set("X-MIM-DevLab-Simulation", "true")
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(struct {
		Messages     []twilioMessageResponse `json:"messages"`
		Page         int                     `json:"page"`
		PageSize     int                     `json:"page_size"`
		Start        int                     `json:"start"`
		End          int                     `json:"end"`
		URI          string                  `json:"uri"`
		FirstPage    string                  `json:"first_page_uri"`
		NextPage     *string                 `json:"next_page_uri"`
		PreviousPage *string                 `json:"previous_page_uri"`
	}{messages, options.page, options.size, options.start, end, smsListURI(r.URL.Path, options, currentToken), smsListURI(r.URL.Path, first, ""), next, nil})
}
