// Package serviceauth authenticates short-lived credentials used by ingest adapters.
package serviceauth

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/transport"
)

var ErrUnauthorized = errors.New("invalid service credential")

// OpenEnvironmentHeader selects an environment for an HTTP capture in open mode.
const OpenEnvironmentHeader = "X-DevLab-Environment"

// CaptureError describes a rejected capture for the configured access mode.
func CaptureError(err error) (int, string) {
	if config.OpenWorkspace {
		if errors.Is(err, ErrUnauthorized) || errors.Is(err, storage.ErrEnvironmentNotFound) {
			return http.StatusBadRequest, "invalid capture environment"
		}
		return http.StatusInternalServerError, "unable to verify capture environment"
	}
	return http.StatusUnauthorized, "invalid service credential"
}

// OpenEnvironment resolves and verifies the configured or requested environment.
func OpenEnvironment(ctx context.Context, requested string) (string, error) {
	if requested == "" {
		requested = config.OpenCaptureEnvironment
	}
	if requested == "" {
		requested = storage.LegacyEnvironmentID
	}
	if _, err := storage.GetProjectEnvironment(ctx, requested); err != nil {
		return "", err
	}
	return requested, nil
}

func openCapture(r *http.Request) (storage.ServiceToken, error) {
	values := r.Header.Values(OpenEnvironmentHeader)
	if len(values) > 1 {
		return storage.ServiceToken{}, ErrUnauthorized
	}
	requested := ""
	if len(values) == 1 {
		requested = strings.TrimSpace(values[0])
		if requested == "" {
			return storage.ServiceToken{}, ErrUnauthorized
		}
	}
	environmentID, err := OpenEnvironment(r.Context(), requested)
	if err != nil {
		return storage.ServiceToken{}, err
	}
	return storage.ServiceToken{EnvironmentID: environmentID, Role: access.Developer}, nil
}

// Authenticate checks a credential and the write permission needed for capture.
func Authenticate(ctx context.Context, secret string) (storage.ServiceToken, error) {
	return authenticate(ctx, secret, access.WriteMessages)
}

func authenticate(ctx context.Context, secret string, permission access.Permission) (storage.ServiceToken, error) {
	token, err := storage.AuthenticateServiceToken(ctx, secret)
	if err != nil || !token.Role.Allows(permission) {
		return storage.ServiceToken{}, ErrUnauthorized
	}
	return token, nil
}

// Bearer authenticates an ingest request without trusting forwarded headers.
func Bearer(r *http.Request) (storage.ServiceToken, error) {
	return bearer(r, access.WriteMessages)
}

// BearerRead permits viewer and developer credentials for scoped reads.
func BearerRead(r *http.Request) (storage.ServiceToken, error) {
	return bearer(r, access.ReadMessages)
}

func bearer(r *http.Request, permission access.Permission) (storage.ServiceToken, error) {
	if config.OpenWorkspace {
		return openCapture(r)
	}
	value, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || !transport.CredentialsAllowed(r, config.AllowInsecureHTTP) {
		return storage.ServiceToken{}, ErrUnauthorized
	}
	return authenticate(r.Context(), value, permission)
}

// APIKey authenticates a capture using the X-API-Key header.
func APIKey(r *http.Request) (storage.ServiceToken, error) {
	return Header(r, "X-API-Key")
}

// Header authenticates a capture using an explicitly named credential header.
func Header(r *http.Request, name string) (storage.ServiceToken, error) {
	return header(r, name, access.WriteMessages)
}

// HeaderRead authenticates a viewer or developer credential for a capture read.
func HeaderRead(r *http.Request, name string) (storage.ServiceToken, error) {
	return header(r, name, access.ReadMessages)
}

func header(r *http.Request, name string, permission access.Permission) (storage.ServiceToken, error) {
	if config.OpenWorkspace {
		return openCapture(r)
	}
	values := r.Header.Values(name)
	if len(values) != 1 || !transport.CredentialsAllowed(r, config.AllowInsecureHTTP) {
		return storage.ServiceToken{}, ErrUnauthorized
	}
	return authenticate(r.Context(), values[0], permission)
}

// Basic authenticates a Twilio-compatible request using its account and token.
func Basic(r *http.Request, account string) (storage.ServiceToken, error) {
	return basic(r, account, access.WriteMessages)
}

// BasicRead authenticates a Twilio-compatible read with an environment viewer or developer token.
func BasicRead(r *http.Request, account string) (storage.ServiceToken, error) {
	return basic(r, account, access.ReadMessages)
}

func basic(r *http.Request, account string, permission access.Permission) (storage.ServiceToken, error) {
	if config.OpenWorkspace {
		return openCapture(r)
	}
	username, password, ok := r.BasicAuth()
	if !ok || username != account || !transport.CredentialsAllowed(r, config.AllowInsecureHTTP) {
		return storage.ServiceToken{}, ErrUnauthorized
	}
	return authenticate(r.Context(), password, permission)
}
