package apiv1

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/ai"
	"github.com/coreydaley/messagepit/internal/html2text"
	"github.com/coreydaley/messagepit/internal/mailevents"
	"github.com/coreydaley/messagepit/internal/mimeparser"
	"github.com/coreydaley/messagepit/internal/qa"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/twilio"
	"github.com/coreydaley/messagepit/internal/websession"
	"github.com/gorilla/mux"
)

func environmentForRequest(w http.ResponseWriter, r *http.Request, permission access.Permission) (storage.ProjectEnvironment, bool) {
	principal, hasPrincipal := websession.CurrentPrincipal(r.Context())
	service, hasService := websession.CurrentServicePrincipal(r.Context())
	if !hasPrincipal && !hasService {
		http.NotFound(w, r)
		return storage.ProjectEnvironment{}, false
	}
	environment, err := storage.GetProjectEnvironment(r.Context(), mux.Vars(r)["env"])
	if err != nil {
		groupError(w, err)
		return storage.ProjectEnvironment{}, false
	}
	if hasService {
		if service.EnvironmentID != environment.ID || !service.Role.Allows(permission) {
			groupError(w, storage.ErrEnvironmentNotFound)
			return storage.ProjectEnvironment{}, false
		}
	} else if !principal.Admin {
		role, err := storage.ProjectRole(r.Context(), environment.ProjectID, principal.Issuer, principal.Subject)
		if err != nil {
			groupError(w, err)
			return storage.ProjectEnvironment{}, false
		}
		if !role.Allows(permission) {
			groupError(w, storage.ErrEnvironmentNotFound)
			return storage.ProjectEnvironment{}, false
		}
	}
	return environment, true
}

// currentEnvironmentIdentity rechecks credentials used by a long-running request.
func currentEnvironmentIdentity(ctx context.Context, environmentID string, permission access.Permission) bool {
	if lifetime := websession.Lifetime(ctx); lifetime != nil && lifetime.Err() != nil {
		return false
	}
	if service, ok := websession.CurrentServicePrincipal(ctx); ok {
		token, err := storage.ActiveServiceToken(ctx, service.ID)
		return err == nil && token.EnvironmentID == environmentID && token.Role.Allows(permission)
	}
	principal, ok := websession.CurrentPrincipal(ctx)
	return ok && (principal.Issuer != websession.LocalIssuer || storage.LocalUserActive(ctx, principal))
}

func recheckEnvironmentRead(w http.ResponseWriter, r *http.Request, environmentID string) bool {
	if !currentEnvironmentIdentity(r.Context(), environmentID, access.ReadMessages) {
		http.NotFound(w, r)
		return false
	}
	_, ok := environmentForRequest(w, r, access.ReadMessages)
	return ok
}

// EnvironmentSimulation reports the test delivery scenario for an authorized record.
func EnvironmentSimulation(w http.ResponseWriter, r *http.Request) {
	id, ok := scopedRecord(w, r)
	if !ok {
		return
	}
	var steps []qa.DeliveryStep
	switch scopedKind(r) {
	case "email":
		message, err := storage.ReadMessageContext(r.Context(), id)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		raw, err := storage.GetMessageRawContext(r.Context(), id)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		parsed, err := mail.ReadMessage(bytes.NewReader(raw))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		scenario := parsed.Header.Get(mailevents.ScenarioHeader)
		if scenario == "" && len(message.To) > 0 && message.To[0] != nil {
			scenario = mailevents.ScenarioFor(message.To[0].Address)
		}
		for _, event := range mailevents.Sequence(scenario) {
			steps = append(steps, qa.DeliveryStep{Status: event})
		}
	case "sms":
		message, err := storage.GetSMSContext(r.Context(), id)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if message.Direction == "inbound" {
			steps = []qa.DeliveryStep{{Status: "received"}}
		} else {
			steps = twilio.SimulatedProgression(message.To)
		}
	default:
		http.NotFound(w, r)
		return
	}
	if !recheckScopedRecord(w, r) {
		return
	}
	groupJSON(w, http.StatusOK, struct {
		Steps []qa.DeliveryStep `json:"steps"`
	}{steps})
}

// EnvironmentSearch searches email, SMS, and webhooks in one authorized environment.
func EnvironmentSearch(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	environment, ok := environmentForRequest(w, r, access.ReadMessages)
	if !ok {
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("query"))
	if query == "" || len(query) > 512 {
		http.Error(w, "A search query of at most 512 bytes is required", http.StatusBadRequest)
		return
	}
	timezone := r.URL.Query().Get("timezone")
	if len(timezone) > 256 {
		http.Error(w, "Invalid timezone", http.StatusBadRequest)
		return
	}
	const limit = 20
	results, err := storage.SearchEnvironmentCapturesContext(r.Context(), environment.ID, query, timezone, limit)
	if err != nil {
		groupError(w, err)
		return
	}
	// The search may outlive the session, token or project grant used to start it.
	if !recheckEnvironmentRead(w, r, environment.ID) {
		return
	}
	type matches struct {
		Messages   any    `json:"messages"`
		Total      int    `json:"total"`
		NextCursor string `json:"next_cursor,omitempty"`
	}
	groupJSON(w, http.StatusOK, struct {
		Email    matches `json:"email"`
		SMS      matches `json:"sms"`
		Webhooks matches `json:"webhooks"`
	}{matches{results.Email, results.EmailTotal, results.EmailNext}, matches{results.SMS, results.SMSTotal, results.SMSNext}, matches{results.Webhooks, results.WebhookTotal, results.WebhookNext}})
}

// EnvironmentCorrelation finds related records without crossing environment boundaries.
func EnvironmentCorrelation(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	environment, ok := environmentForRequest(w, r, access.ReadMessages)
	if !ok {
		return
	}
	query := r.URL.Query()
	limits, hasLimit := query["limit"]
	cursors, hasCursor := query["cursor"]
	limit := 100
	if hasLimit {
		if len(limits) != 1 {
			http.Error(w, "Invalid page", http.StatusBadRequest)
			return
		}
		value, err := strconv.Atoi(limits[0])
		if err != nil || value < 1 || value > 100 {
			http.Error(w, "Invalid page", http.StatusBadRequest)
			return
		}
		limit = value
	}
	cursor := ""
	if hasCursor {
		if len(cursors) != 1 || cursors[0] == "" {
			http.Error(w, "Invalid page", http.StatusBadRequest)
			return
		}
		cursor = cursors[0]
	}
	records, next, err := storage.ListCorrelatedRecordsPage(r.Context(), environment.ID, mux.Vars(r)["correlation"], cursor, limit)
	if err != nil {
		groupError(w, err)
		return
	}
	if !recheckCorrelationPage(w, r, environment.ID, records) {
		return
	}
	groupJSON(w, http.StatusOK, struct {
		Records    []storage.CorrelatedRecord `json:"records"`
		NextCursor string                     `json:"next_cursor"`
	}{records, next})
}

// EnvironmentCorrelationTimeline returns paginated capture previews for a test run.
func EnvironmentCorrelationTimeline(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	environment, ok := environmentForRequest(w, r, access.ReadMessages)
	if !ok {
		return
	}
	query := r.URL.Query()
	cursors, cursorMode := query["cursor"]
	if cursorMode && (len(cursors) != 1 || query.Has("start") || len(query["limit"]) > 1 || (query.Has("limit") && query.Get("limit") == "")) {
		http.Error(w, "Invalid page", http.StatusBadRequest)
		return
	}
	start, limit := 0, 20
	if raw := query.Get("start"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 0 {
			http.Error(w, "Invalid page", http.StatusBadRequest)
			return
		}
		start = value
	}
	if raw := query.Get("limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 50 {
			http.Error(w, "Invalid page", http.StatusBadRequest)
			return
		}
		limit = value
	}
	var records []storage.CorrelationSummary
	var total int
	var next string
	var err error
	if cursorMode {
		records, total, next, err = storage.ListCorrelationTimelinePage(r.Context(), environment.ID, mux.Vars(r)["correlation"], cursors[0], limit)
	} else {
		records, total, err = storage.ListCorrelationTimeline(r.Context(), environment.ID, mux.Vars(r)["correlation"], start, limit)
	}
	if err != nil {
		groupError(w, err)
		return
	}
	keys := make([]storage.CorrelatedRecord, len(records))
	for i, record := range records {
		keys[i] = storage.CorrelatedRecord{Kind: record.Kind, ID: record.ID}
	}
	if !recheckCorrelationPage(w, r, environment.ID, keys) {
		return
	}
	if cursorMode {
		groupJSON(w, http.StatusOK, struct {
			Records    []storage.CorrelationSummary `json:"records"`
			Total      int                          `json:"total"`
			NextCursor string                       `json:"next_cursor"`
		}{records, total, next})
		return
	}
	groupJSON(w, http.StatusOK, struct {
		Records []storage.CorrelationSummary `json:"records"`
		Total   int                          `json:"total"`
	}{records, total})
}

func recheckCorrelationPage(w http.ResponseWriter, r *http.Request, environmentID string, records []storage.CorrelatedRecord) bool {
	if !recheckEnvironmentRead(w, r, environmentID) {
		return false
	}
	owned, err := storage.CorrelatedRecordsStillOwned(r.Context(), environmentID, mux.Vars(r)["correlation"], records)
	if err != nil {
		groupError(w, err)
		return false
	}
	if !owned {
		http.NotFound(w, r)
		return false
	}
	return recheckEnvironmentRead(w, r, environmentID)
}

const correlationCodeScanTimeout = 20 * time.Second

// Bound concurrent large scans sharing the single database connection.
var correlationCodeSlots = make(chan struct{}, 4)

// EnvironmentCorrelationCode finds one unambiguous code in a correlated test run.
func EnvironmentCorrelationCode(w http.ResponseWriter, r *http.Request) {
	environmentCorrelationCode(w, r, verificationCodeForRecordContext)
}

func environmentCorrelationCode(w http.ResponseWriter, r *http.Request, readCode func(context.Context, string, string) (string, error)) {
	w.Header().Set("Cache-Control", "no-store")
	environment, ok := environmentForRequest(w, r, access.ReadMessages)
	if !ok {
		return
	}
	channel := r.URL.Query().Get("kind")
	if channel != "messages" && channel != "sms" {
		http.Error(w, "Choose messages or sms", http.StatusBadRequest)
		return
	}
	kind := channel
	if kind == "messages" {
		kind = "email"
	}
	select {
	case correlationCodeSlots <- struct{}{}:
		defer func() { <-correlationCodeSlots }()
	default:
		http.Error(w, "Verification code lookup is busy; retry the request", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), correlationCodeScanTimeout)
	defer cancel()
	if lifetime := websession.Lifetime(r.Context()); lifetime != nil {
		stop := context.AfterFunc(lifetime, cancel)
		defer stop()
	}
	status, message := http.StatusOK, ""
	var code string
	correlationID := mux.Vars(r)["correlation"]
	initial, err := scanCorrelatedCodeRecords(ctx, environment.ID, correlationID, kind, func(id string) {
		if status != http.StatusOK {
			return
		}
		candidate, err := readCode(ctx, kind, id)
		switch {
		case errors.Is(err, qa.ErrNoCode):
			return
		case errors.Is(err, qa.ErrAmbiguousCode):
			status, message = http.StatusConflict, "Multiple verification codes found"
		case errors.Is(err, qa.ErrUnsupportedCode):
			status, message = http.StatusUnprocessableEntity, "Unsupported verification code digits"
		case errors.Is(err, qa.ErrUnsupportedFormat):
			status, message = http.StatusUnprocessableEntity, "Unsupported verification code format"
		case err != nil:
			status, message = http.StatusServiceUnavailable, "A correlated capture could not be read; retry the request"
		case code != "" && code != candidate:
			status, message = http.StatusConflict, "Multiple verification codes found"
		default:
			code = candidate
		}
	})
	if errors.Is(err, storage.ErrInvalidCorrelationID) {
		groupError(w, err)
		return
	}
	if err == nil && status == http.StatusOK && code == "" {
		status, message = http.StatusNotFound, "No verification code found"
	}
	// Compare ordered-ID digests so a change during inspection fails closed.
	if err == nil {
		var current [sha256.Size]byte
		current, err = scanCorrelatedCodeRecords(ctx, environment.ID, correlationID, kind, nil)
		if current != initial {
			err = errors.New("correlated captures changed")
		}
	}
	if err != nil {
		status, message = http.StatusServiceUnavailable, "Correlated captures changed or could not be read; retry the request"
	}
	if !recheckEnvironmentRead(w, r, environment.ID) {
		return
	}
	if status != http.StatusOK {
		http.Error(w, message, status)
		return
	}
	groupJSON(w, http.StatusOK, struct {
		Code string `json:"code"`
	}{code})
}

// scanCorrelatedCodeRecords compares complete page sequences using constant memory.
func scanCorrelatedCodeRecords(ctx context.Context, environmentID, correlationID, kind string, visit func(string)) ([sha256.Size]byte, error) {
	hash := sha256.New()
	var cursor *storage.CorrelatedCodeCursor
	for {
		ids, next, err := storage.ListCorrelatedCodeRecordsPage(ctx, environmentID, correlationID, kind, cursor)
		if err != nil {
			return [sha256.Size]byte{}, err
		}
		for _, id := range ids {
			_, _ = hash.Write([]byte(id))
			_, _ = hash.Write([]byte{0})
			if visit != nil {
				visit(id)
			}
			if err := ctx.Err(); err != nil {
				return [sha256.Size]byte{}, err
			}
		}
		if next == nil {
			break
		}
		cursor = next
	}
	var result [sha256.Size]byte
	copy(result[:], hash.Sum(nil))
	return result, nil
}

// EnvironmentRetention reads or updates the opt-in cleanup policy.
func EnvironmentRetention(w http.ResponseWriter, r *http.Request) {
	permission := access.ReadMessages
	if r.Method == http.MethodPut {
		permission = access.ManageProject
	}
	environment, ok := environmentForRequest(w, r, permission)
	if !ok {
		return
	}
	if r.Method == http.MethodPut {
		var input struct {
			MaxAgeSeconds *int64 `json:"max_age_seconds"`
		}
		if !decodeGroupJSON(w, r, &input) {
			return
		}
		if input.MaxAgeSeconds == nil {
			groupError(w, storage.ErrInvalidRetention)
			return
		}
		if err := storage.SetEnvironmentRetention(r.Context(), environment.ID, *input.MaxAgeSeconds); err != nil {
			groupError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	seconds, err := storage.EnvironmentRetention(r.Context(), environment.ID)
	if err != nil {
		groupError(w, err)
		return
	}
	groupJSON(w, http.StatusOK, struct {
		MaxAgeSeconds int64 `json:"max_age_seconds"`
	}{seconds})
}

// EnvironmentAIStatus reports whether optional AI assistance is configured.
func EnvironmentAIStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	environment, ok := environmentForRequest(w, r, access.ReadMessages)
	if !ok {
		return
	}
	catalog, err := effectiveAICatalog(r.Context())
	if !recheckEnvironmentRead(w, r, environment.ID) {
		return
	}
	if err != nil {
		http.Error(w, "AI provider settings are unavailable", http.StatusServiceUnavailable)
		return
	}
	groupJSON(w, http.StatusOK, struct {
		Enabled   bool              `json:"enabled"`
		Providers []ai.ProviderInfo `json:"providers"`
	}{catalog.Enabled(), catalog.Providers()})
}

// EnvironmentSummary explicitly sends one authorized record to the configured AI service.
func EnvironmentSummary(w http.ResponseWriter, r *http.Request) {
	environmentAIRequest(w, r, ai.Summarize, "summary")
}

// EnvironmentTestIdeas requests reviewable QA suggestions for one record.
func EnvironmentTestIdeas(w http.ResponseWriter, r *http.Request) {
	environmentAIRequest(w, r, ai.GenerateTestIdeas, "ideas")
}

// Bound capture preparation and provider calls across all scoped AI actions.
var aiRequestSlots = make(chan struct{}, 4)

func environmentAIRequest(w http.ResponseWriter, r *http.Request, action func(context.Context, ai.Config, string, string) (string, error), field string) {
	w.Header().Set("Cache-Control", "no-store")
	id, ok := scopedRecord(w, r)
	if !ok {
		return
	}
	aiCatalogLock.RLock()
	defer aiCatalogLock.RUnlock()
	catalog, err := effectiveAICatalog(r.Context())
	if err != nil {
		if !recheckScopedRecord(w, r) {
			return
		}
		http.Error(w, "AI provider settings are unavailable", http.StatusServiceUnavailable)
		return
	}
	if !catalog.Enabled() {
		if !recheckScopedRecord(w, r) {
			return
		}
		http.Error(w, "AI is not configured", http.StatusServiceUnavailable)
		return
	}
	var input struct {
		Provider string `json:"provider"`
		Model    string `json:"model"`
	}
	if r.ContentLength != 0 && !decodeGroupJSON(w, r, &input) {
		return
	}
	selected, ok := catalog.Select(input.Provider, input.Model)
	if !ok {
		if !recheckScopedRecord(w, r) {
			return
		}
		http.Error(w, "Select an approved AI provider and model", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	if lifetime := websession.Lifetime(ctx); lifetime != nil {
		if lifetime.Err() != nil {
			http.NotFound(w, r)
			return
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		stop := context.AfterFunc(lifetime, cancel)
		defer func() { stop(); cancel() }()
	}
	if ctx.Err() != nil {
		http.NotFound(w, r)
		return
	}
	select {
	case aiRequestSlots <- struct{}{}:
		defer func() { <-aiRequestSlots }()
	default:
		if !recheckScopedRecord(w, r) {
			return
		}
		w.Header().Set("Retry-After", "1")
		http.Error(w, "AI is busy; retry the request", http.StatusServiceUnavailable)
		return
	}
	var content string
	switch scopedKind(r) {
	case "email":
		message, err := storage.ReadMessageContext(ctx, id)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		body := message.Text
		if body == "" && message.HTML != "" {
			body = html2text.Strip(message.HTML, false)
		}
		content = "Subject: " + message.Subject + "\n\n" + body
	case "sms":
		message, err := storage.GetSMSContext(ctx, id)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		content = message.Body
	case "webhook":
		message, err := storage.GetWebhookContext(ctx, id)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		content = message.Method + " " + message.Path + "\n\n" + message.Body
	default:
		http.NotFound(w, r)
		return
	}
	// Loading the record can outlive access or its ownership. Check before any
	// selected content leaves the application, as well as after the model reply.
	if !recheckScopedRecord(w, r) {
		return
	}
	result, err := action(ctx, selected, scopedKind(r), content)
	// A model request can outlive the user's access or the selected record.
	if !recheckScopedRecord(w, r) {
		return
	}
	if err != nil {
		http.Error(w, "AI service unavailable", http.StatusBadGateway)
		return
	}
	groupJSON(w, http.StatusOK, map[string]any{field: result, "input_truncated": len(content) > ai.MaxInputBytes})
}

func verificationCodeForRecord(kind, id string) (string, error) {
	return verificationCodeForRecordContext(context.Background(), kind, id)
}

func verificationCodeForRecordContext(ctx context.Context, kind, id string) (string, error) {
	var body string
	switch kind {
	case "email":
		message, err := storage.ReadMessageContext(ctx, id)
		if err != nil {
			return "", err
		}
		body = message.Text
		if body == "" && message.HTML != "" {
			body = html2text.Strip(message.HTML, false)
		}
		return qa.EmailVerificationCode(message.Subject, body)
	case "sms":
		message, err := storage.GetSMSContext(ctx, id)
		if err != nil {
			return "", err
		}
		body = message.Body
	default:
		return "", storage.ErrRecordNotFound
	}
	return qa.VerificationCode(body)
}

// EnvironmentVerificationCode returns a unique labeled code from an authorized record.
func EnvironmentVerificationCode(w http.ResponseWriter, r *http.Request) {
	environmentVerificationCode(w, r, verificationCodeForRecord)
}

func environmentVerificationCode(w http.ResponseWriter, r *http.Request, readCode func(string, string) (string, error)) {
	w.Header().Set("Cache-Control", "no-store")
	id, ok := scopedRecord(w, r)
	if !ok {
		return
	}
	code, err := readCode(scopedKind(r), id)
	if !recheckScopedRecord(w, r) {
		return
	}
	if errors.Is(err, qa.ErrNoCode) {
		http.Error(w, "No verification code found", http.StatusNotFound)
		return
	}
	if errors.Is(err, qa.ErrAmbiguousCode) {
		http.Error(w, "Multiple verification codes found", http.StatusConflict)
		return
	}
	if errors.Is(err, qa.ErrUnsupportedCode) {
		http.Error(w, "Unsupported verification code digits", http.StatusUnprocessableEntity)
		return
	}
	if errors.Is(err, qa.ErrUnsupportedFormat) {
		http.Error(w, "Unsupported verification code format", http.StatusUnprocessableEntity)
		return
	}
	if err != nil {
		http.NotFound(w, r)
		return
	}
	groupJSON(w, http.StatusOK, struct {
		Code string `json:"code"`
	}{code})
}

// EnvironmentTokens lists or issues environment-scoped service tokens.
func EnvironmentTokens(w http.ResponseWriter, r *http.Request) {
	environment, ok := environmentForRequest(w, r, access.ManageProject)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodGet {
		tokens, err := storage.ListServiceTokens(r.Context(), environment.ID)
		if err != nil {
			groupError(w, err)
			return
		}
		groupJSON(w, http.StatusOK, struct {
			Tokens []storage.ServiceToken `json:"tokens"`
		}{tokens})
		return
	}
	var input struct {
		Name       string      `json:"name"`
		Role       access.Role `json:"role"`
		TTLSeconds int64       `json:"ttl_seconds"`
	}
	if !decodeGroupJSON(w, r, &input) {
		return
	}
	if input.TTLSeconds == 0 {
		input.TTLSeconds = 3600
	}
	if input.TTLSeconds < 60 || input.TTLSeconds > int64(storage.MaxServiceTokenLifetime/time.Second) {
		groupError(w, storage.ErrInvalidTokenRequest)
		return
	}
	token, secret, err := storage.IssueServiceToken(r.Context(), environment.ID, input.Name, input.Role, time.Duration(input.TTLSeconds)*time.Second)
	if err != nil {
		groupError(w, err)
		return
	}
	groupJSON(w, http.StatusCreated, struct {
		Token  storage.ServiceToken `json:"token"`
		Secret string               `json:"secret"`
	}{token, secret})
}

// RevokeEnvironmentToken revokes one environment's service token.
func RevokeEnvironmentToken(w http.ResponseWriter, r *http.Request) {
	environment, ok := environmentForRequest(w, r, access.ManageProject)
	if !ok {
		return
	}
	if err := storage.RevokeServiceToken(r.Context(), environment.ID, mux.Vars(r)["token"]); err != nil {
		groupError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func scopedKind(r *http.Request) string {
	switch mux.Vars(r)["kind"] {
	case "messages":
		return "email"
	case "sms":
		return "sms"
	case "webhooks":
		return "webhook"
	default:
		return ""
	}
}

func scopedRecord(w http.ResponseWriter, r *http.Request) (string, bool) {
	environment, ok := environmentForRequest(w, r, access.ReadMessages)
	if !ok {
		return "", false
	}
	id := mux.Vars(r)["record"]
	// Legacy Mailpit handlers interpret this value as the instance-wide latest
	// record. Scoped routes must never permit that shortcut.
	if id == "latest" {
		http.NotFound(w, r)
		return "", false
	}
	owned, err := storage.RecordInEnvironment(r.Context(), scopedKind(r), id, environment.ID)
	if err != nil {
		groupError(w, err)
		return "", false
	}
	if !owned {
		http.NotFound(w, r)
		return "", false
	}
	return id, true
}

func recheckScopedRecord(w http.ResponseWriter, r *http.Request) bool {
	if !currentEnvironmentIdentity(r.Context(), mux.Vars(r)["env"], access.ReadMessages) {
		http.NotFound(w, r)
		return false
	}
	_, ok := scopedRecord(w, r)
	return ok
}

// EnvironmentCaptureFacets summarizes the captures matching a scoped search on one
// channel: counts plus the most frequent values, for building search filters.
func EnvironmentCaptureFacets(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	environment, ok := environmentForRequest(w, r, access.ReadMessages)
	if !ok {
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("query"))
	if len(query) > 512 {
		http.Error(w, "Search query is too long", http.StatusBadRequest)
		return
	}
	timezone := r.URL.Query().Get("timezone")
	var facets any
	var err error
	switch scopedKind(r) {
	case "email":
		facets, err = storage.EnvironmentEmailFacets(r.Context(), environment.ID, query, timezone)
	case "sms":
		facets, err = storage.EnvironmentSMSFacets(r.Context(), environment.ID, query, timezone)
	case "webhook":
		facets, err = storage.EnvironmentWebhookFacets(r.Context(), environment.ID, query, timezone)
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		groupError(w, err)
		return
	}
	if !recheckEnvironmentRead(w, r, environment.ID) {
		return
	}
	groupJSON(w, http.StatusOK, facets)
}

// EnvironmentMessages lists records only from an authorized environment.
func EnvironmentMessages(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	environment, ok := environmentForRequest(w, r, access.ReadMessages)
	if !ok {
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("query"))
	if len(query) > 512 {
		http.Error(w, "Search query is too long", http.StatusBadRequest)
		return
	}
	params := r.URL.Query()
	sorts := params["sort"]
	sort := params.Get("sort")
	if len(sorts) > 1 || !storage.ValidCaptureSort(scopedKind(r), sort) {
		http.Error(w, "Invalid sort", http.StatusBadRequest)
		return
	}
	if cursors, useCursor := params["cursor"]; useCursor {
		limits, hasLimit := params["limit"]
		if len(cursors) != 1 || params.Has("start") || params.Has("before") || hasLimit && len(limits) != 1 {
			http.Error(w, "Invalid page", http.StatusBadRequest)
			return
		}
		limit := 50
		if hasLimit {
			var err error
			limit, err = strconv.Atoi(limits[0])
			if err != nil || limit < 1 || limit > 100 {
				http.Error(w, "Invalid page", http.StatusBadRequest)
				return
			}
		}
		page, err := storage.ListEnvironmentCapturePageSorted(r.Context(), environment.ID, scopedKind(r), query, params.Get("timezone"), sort, cursors[0], limit)
		if err != nil {
			groupError(w, err)
			return
		}
		if !recheckEnvironmentRead(w, r, environment.ID) {
			return
		}
		groupJSON(w, http.StatusOK, page)
		return
	}
	if sort != "" && sort != storage.CaptureSortNewest {
		http.Error(w, "Sorting requires cursor pagination", http.StatusBadRequest)
		return
	}
	start, before, limit := getStartLimit(r)
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var items any
	var err error
	var total *int
	count := 0
	switch scopedKind(r) {
	case "email":
		if query != "" {
			items, count, err = storage.SearchEnvironmentMessagesContext(r.Context(), environment.ID, query, r.URL.Query().Get("timezone"), start, before, limit)
		} else {
			items, err = storage.ListEnvironmentMessagesContext(r.Context(), environment.ID, start, before, limit)
		}
	case "sms":
		if query != "" {
			items, count, err = storage.SearchEnvironmentSMSContext(r.Context(), environment.ID, query, start, limit)
		} else {
			items, err = storage.ListEnvironmentSMSContext(r.Context(), environment.ID, start, limit)
		}
	case "webhook":
		if query != "" {
			items, count, err = storage.SearchEnvironmentWebhooksContext(r.Context(), environment.ID, query, start, limit)
		} else {
			items, err = storage.ListEnvironmentWebhooksContext(r.Context(), environment.ID, start, limit)
		}
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		groupError(w, err)
		return
	}
	if !recheckEnvironmentRead(w, r, environment.ID) {
		return
	}
	if query != "" {
		total = &count
	}
	groupJSON(w, http.StatusOK, struct {
		Messages any  `json:"messages"`
		Total    *int `json:"total,omitempty"`
	}{items, total})
}

// EnvironmentMessage returns a single authorized record without changing its read status.
func EnvironmentMessage(w http.ResponseWriter, r *http.Request) {
	id, ok := scopedRecord(w, r)
	if !ok {
		return
	}
	var item any
	var err error
	switch scopedKind(r) {
	case "email":
		var message *storage.Message
		message, err = storage.ReadMessageContext(r.Context(), id)
		if err == nil {
			item = struct {
				*storage.Message
				TextIsGenerated bool `json:"TextIsGenerated"`
			}{message, message.TextIsGenerated}
		}
	case "sms":
		item, err = storage.GetSMSContext(r.Context(), id)
	case "webhook":
		var message storage.WebhookRequest
		message, err = storage.GetWebhookContext(r.Context(), id)
		if err == nil {
			storage.RedactWebhookCredentialHeaders(message.Headers)
			item = message
		}
	default:
		http.NotFound(w, r)
		return
	}
	if !recheckScopedRecord(w, r) {
		return
	}
	if err != nil {
		if mimeparser.IsPartLimitError(err) {
			http.Error(w, "Email has too many MIME parts to inspect", http.StatusUnprocessableEntity)
		} else if errors.Is(err, storage.ErrUnreadableCapture) {
			groupError(w, err)
		} else {
			http.NotFound(w, r)
		}
		return
	}
	groupJSON(w, http.StatusOK, item)
}

// DeleteEnvironmentMessage removes an authorized record from its environment.
func DeleteEnvironmentMessage(w http.ResponseWriter, r *http.Request) {
	environment, ok := environmentForRequest(w, r, access.WriteMessages)
	if !ok {
		return
	}
	if err := storage.DeleteEnvironmentRecord(r.Context(), scopedKind(r), mux.Vars(r)["record"], environment.ID); err != nil {
		groupError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// EnvironmentMessageRaw returns raw email from an authorized environment.
func EnvironmentMessageRaw(w http.ResponseWriter, r *http.Request) {
	id, ok := scopedRecord(w, r)
	if !ok {
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	downloadRaw(w, mux.SetURLVars(r, map[string]string{"id": id}), func() bool { return recheckScopedRecord(w, r) })
}

// EnvironmentMessageHeaders returns headers for an authorized email.
func EnvironmentMessageHeaders(w http.ResponseWriter, r *http.Request) {
	id, ok := scopedRecord(w, r)
	if !ok {
		return
	}
	getHeaders(w, mux.SetURLVars(r, map[string]string{"id": id}), func() bool { return recheckScopedRecord(w, r) })
}

// EnvironmentHTMLCheck checks an authorized email's HTML compatibility.
func EnvironmentHTMLCheck(w http.ResponseWriter, r *http.Request) {
	id, ok := scopedRecord(w, r)
	if !ok {
		return
	}
	htmlCheck(w, mux.SetURLVars(r, map[string]string{"id": id}), func() bool { return recheckScopedRecord(w, r) })
}

// EnvironmentAttachment returns an attachment from an authorized email.
func EnvironmentAttachment(w http.ResponseWriter, r *http.Request) {
	id, ok := scopedRecord(w, r)
	if !ok {
		return
	}
	downloadAttachment(w, mux.SetURLVars(r, map[string]string{"id": id, "partID": mux.Vars(r)["partID"]}), true, func() bool { return recheckScopedRecord(w, r) })
}
