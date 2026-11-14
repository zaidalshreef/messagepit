package apiv1

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/callbackpolicy"
	"github.com/coreydaley/messagepit/internal/qa"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
	"golang.org/x/net/http/httpguts"
)

var (
	errReplayNotFound    = errors.New("replay capture or access not found")
	errReplayDenied      = errors.New("replay destination not approved")
	errReplayUnavailable = errors.New("replay unavailable")
	webhookReplaySlots   = make(chan struct{}, 4)
)

// EnvironmentWebhookReplay sends one captured request to an approved receiver.
func EnvironmentWebhookReplay(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	environment, ok := environmentForRequest(w, r, access.WriteMessages)
	if !ok {
		return
	}
	id, ok := scopedRecord(w, r)
	if !ok {
		return
	}
	const limit = 4096
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil || qa.ValidateStrictJSON(r.Context(), data, limit) != nil {
		http.Error(w, "Invalid replay request", http.StatusBadRequest)
		return
	}
	var input struct {
		URL            string `json:"url"`
		IncludeHeaders bool   `json:"include_headers"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || input.URL == "" || len(input.URL) > 2048 {
		http.Error(w, "Invalid replay request", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if lifetime := websession.Lifetime(r.Context()); lifetime != nil {
		stop := context.AfterFunc(lifetime, cancel)
		defer stop()
	}
	authorize := func(ctx context.Context) (callbackpolicy.Destination, error) {
		return authorizeWebhookReplay(ctx, environment.ID, id, input.URL)
	}
	if _, err := authorize(ctx); err != nil {
		webhookReplayError(w, err)
		return
	}
	select {
	case webhookReplaySlots <- struct{}{}:
		defer func() { <-webhookReplaySlots }()
	default:
		w.Header().Set("Retry-After", "1")
		http.Error(w, "Replay is busy", http.StatusServiceUnavailable)
		return
	}
	capture, readErr := storage.ReadWebhookReplayContext(ctx, id)
	if _, err := authorize(ctx); err != nil {
		webhookReplayError(w, err)
		return
	}
	if readErr != nil {
		switch {
		case errors.Is(readErr, sql.ErrNoRows):
			http.NotFound(w, r)
		case errors.Is(readErr, storage.ErrWebhookReplayTooLarge):
			http.Error(w, "Captured request exceeds replay limits", http.StatusRequestEntityTooLarge)
		case errors.Is(readErr, storage.ErrUnreadableCapture):
			http.Error(w, "Unable to read captured request", http.StatusUnprocessableEntity)
		default:
			http.Error(w, "Unable to read captured request", http.StatusInternalServerError)
		}
		return
	}
	headers, err := webhookReplayHeaders(ctx, capture, input.IncludeHeaders)
	if err != nil || !httpguts.ValidHeaderFieldName(capture.Method) || strings.EqualFold(capture.Method, http.MethodConnect) {
		http.Error(w, "Captured request cannot be replayed", http.StatusUnprocessableEntity)
		return
	}
	request, err := http.NewRequestWithContext(ctx, capture.Method, input.URL, bytes.NewReader(capture.Body))
	if err != nil {
		http.Error(w, "Invalid replay request", http.StatusBadRequest)
		return
	}
	request.Header = headers
	transport := callbackpolicy.Transport(authorize)
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		if errors.Is(err, errReplayNotFound) || errors.Is(err, errReplayDenied) || errors.Is(err, errReplayUnavailable) {
			webhookReplayError(w, err)
		} else {
			http.Error(w, "Could not confirm replay; check the receiver", http.StatusBadGateway)
		}
		return
	}
	defer func() { _ = response.Body.Close() }()
	if _, err := authorize(ctx); err != nil {
		webhookReplayError(w, err)
		return
	}
	groupJSON(w, http.StatusOK, struct {
		Status int `json:"status"`
	}{Status: response.StatusCode})
}

func authorizeWebhookReplay(ctx context.Context, environmentID, id, target string) (callbackpolicy.Destination, error) {
	if !currentEnvironmentIdentity(ctx, environmentID, access.WriteMessages) {
		return callbackpolicy.Destination{}, errReplayNotFound
	}
	environment, err := storage.GetProjectEnvironment(ctx, environmentID)
	if errors.Is(err, storage.ErrEnvironmentNotFound) {
		return callbackpolicy.Destination{}, errReplayNotFound
	}
	if err != nil {
		return callbackpolicy.Destination{}, errReplayUnavailable
	}
	if principal, ok := websession.CurrentPrincipal(ctx); ok && !principal.Admin {
		role, err := storage.ProjectRole(ctx, environment.ProjectID, principal.Issuer, principal.Subject)
		if err != nil {
			return callbackpolicy.Destination{}, errReplayUnavailable
		}
		if !role.Allows(access.WriteMessages) {
			return callbackpolicy.Destination{}, errReplayNotFound
		}
	}
	owned, err := storage.RecordInEnvironment(ctx, "webhook", id, environmentID)
	if err != nil {
		return callbackpolicy.Destination{}, errReplayUnavailable
	}
	if !owned {
		return callbackpolicy.Destination{}, errReplayNotFound
	}
	var policy callbackpolicy.Policy
	if config.ScopedWebhookReplayPolicyFile != "" {
		policy, err = callbackpolicy.Load(config.ScopedWebhookReplayPolicyFile)
	} else {
		var document string
		var present bool
		document, present, err = storage.LoadManagedWebhookReplayPolicy(ctx, environmentID)
		if err == nil && !present {
			return callbackpolicy.Destination{}, errReplayUnavailable
		}
		if err == nil {
			policy, err = callbackpolicy.Parse([]byte(document))
		}
	}
	if err != nil {
		return callbackpolicy.Destination{}, errReplayUnavailable
	}
	destination, ok := policy.Destination(environmentID, target)
	if !ok {
		return callbackpolicy.Destination{}, errReplayDenied
	}
	return destination, nil
}

func webhookReplayError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errReplayNotFound):
		http.Error(w, "Captured request not found", http.StatusNotFound)
	case errors.Is(err, errReplayDenied):
		http.Error(w, "Destination is not approved", http.StatusForbidden)
	default:
		http.Error(w, "Replay is unavailable", http.StatusServiceUnavailable)
	}
}

func webhookReplayHeaders(ctx context.Context, capture storage.WebhookReplayData, include bool) (http.Header, error) {
	headers := map[string][]string{}
	if capture.Headers != "" {
		if qa.ValidateStrictJSON(ctx, []byte(capture.Headers), storage.MaxWebhookReplayHeaderBytes) != nil || json.Unmarshal([]byte(capture.Headers), &headers) != nil {
			return nil, errors.New("invalid captured headers")
		}
	}
	blocked := map[string]bool{
		"connection": true, "proxy-connection": true, "keep-alive": true,
		"transfer-encoding": true, "te": true, "trailer": true, "upgrade": true,
		"host": true, "content-length": true,
	}
	for name, values := range headers {
		if strings.EqualFold(name, "Connection") {
			for _, value := range values {
				for _, name := range strings.Split(value, ",") {
					blocked[strings.ToLower(strings.TrimSpace(name))] = true
				}
			}
		}
	}
	names := make([]string, 0, len(headers))
	for name := range headers {
		names = append(names, name)
	}
	sort.Strings(names)
	result := make(http.Header)
	for _, name := range names {
		if !httpguts.ValidHeaderFieldName(name) {
			return nil, errors.New("invalid captured header")
		}
		for _, value := range headers[name] {
			if !httpguts.ValidHeaderFieldValue(value) {
				return nil, errors.New("invalid captured header")
			}
			if !storage.IsWebhookCredentialHeader(name) && !blocked[strings.ToLower(name)] && (include || strings.EqualFold(name, "Content-Type")) {
				result.Add(name, value)
			}
		}
	}
	if result.Get("Content-Type") == "" && capture.ContentType != "" && !blocked["content-type"] {
		if !httpguts.ValidHeaderFieldValue(capture.ContentType) {
			return nil, errors.New("invalid captured content type")
		}
		result.Set("Content-Type", capture.ContentType)
	}
	result.Set("X-MIM-DevLab-Replay", "true")
	return result, nil
}
