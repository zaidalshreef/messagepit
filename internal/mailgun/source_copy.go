package mailgun

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/mailadapter"
	"github.com/coreydaley/messagepit/internal/mailaddress"
	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
	"github.com/gorilla/mux"
)

const (
	maxSourceCopyRequestBytes = 2 << 20
	maxSourceCopyFieldsBytes  = 512 << 10
	maxSourceCopyFields       = 1000
)

var errSourceCopyTooLarge = errors.New("recipient request too large")

func sourceWriteCredential(r *http.Request) (storage.ServiceToken, error) {
	if len(r.Header.Values("Authorization")) > 1 {
		return storage.ServiceToken{}, serviceauth.ErrUnauthorized
	}
	if config.WorkspaceEnabled() {
		return serviceauth.Basic(r, "api")
	}
	return sourceReadCredential(r)
}

func sourceWriteAuthorized(r *http.Request, original storage.ServiceToken) bool {
	current, err := sourceWriteCredential(r)
	return err == nil && current.ID == original.ID && current.EnvironmentID == original.EnvironmentID
}

func sourceCopyRecipients(w http.ResponseWriter, r *http.Request) ([]string, error) {
	if len(r.Header.Values("Content-Type")) != 1 {
		return nil, mailaddress.ErrInvalidRecipients
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/form-data" {
		return nil, mailaddress.ErrInvalidRecipients
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxSourceCopyRequestBytes)
	reader, err := r.MultipartReader()
	if err != nil {
		return nil, mailaddress.ErrInvalidRecipients
	}
	fields := make([]string, 0)
	total := 0
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var over *http.MaxBytesError
			if errors.As(err, &over) {
				return nil, errSourceCopyTooLarge
			}
			return nil, mailaddress.ErrInvalidRecipients
		}
		if len(fields) >= maxSourceCopyFields || len(part.Header.Values("Content-Disposition")) != 1 {
			return nil, mailaddress.ErrInvalidRecipients
		}
		disposition, params, err := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
		_, file := params["filename"]
		if err != nil || disposition != "form-data" || params["name"] != "to" || file {
			return nil, mailaddress.ErrInvalidRecipients
		}
		data, err := io.ReadAll(io.LimitReader(part, int64(maxSourceCopyFieldsBytes-total+1)))
		if err != nil {
			var over *http.MaxBytesError
			if errors.As(err, &over) {
				return nil, errSourceCopyTooLarge
			}
			return nil, mailaddress.ErrInvalidRecipients
		}
		total += len(data)
		if total > maxSourceCopyFieldsBytes {
			return nil, errSourceCopyTooLarge
		}
		fields = append(fields, string(data))
	}
	if _, err := io.Copy(io.Discard, r.Body); err != nil {
		var over *http.MaxBytesError
		if errors.As(err, &over) {
			return nil, errSourceCopyTooLarge
		}
		return nil, mailaddress.ErrInvalidRecipients
	}
	return mailaddress.ParseRecipientFields(fields)
}

// CopyStoredSourceMessage creates a local capture; it never sends email.
func CopyStoredSourceMessage(w http.ResponseWriter, r *http.Request) {
	withSourceAccess(w, r, sourceWriteCredential, "message copy is busy; retry", func(r *http.Request, token storage.ServiceToken, domain string) {
		validationOnly, validationErr := mailadapter.ValidationOnly(r)
		if validationErr != nil || validationOnly {
			jsonError(w, http.StatusBadRequest, "validation-only is unavailable for message copies")
			return
		}
		encodings := r.Header.Values("Content-Encoding")
		if len(encodings) > 1 || len(encodings) == 1 && !strings.EqualFold(strings.TrimSpace(encodings[0]), "identity") {
			jsonError(w, http.StatusUnsupportedMediaType, "unsupported content encoding")
			return
		}
		recipients, err := sourceCopyRecipients(w, r)
		if err != nil {
			if errors.Is(err, errSourceCopyTooLarge) {
				jsonError(w, http.StatusRequestEntityTooLarge, "recipient request too large")
			} else {
				jsonError(w, http.StatusBadRequest, "invalid recipients")
			}
			return
		}
		ctx := r.Context()
		if config.OpenWorkspace {
			ctx = websession.WithPrincipal(ctx, websession.Principal{Issuer: websession.OpenIssuer, Subject: "open-workspace", Admin: true})
		} else if config.WorkspaceEnabled() {
			ctx = websession.WithServicePrincipal(ctx, websession.ServicePrincipal{ID: token.ID, EnvironmentID: token.EnvironmentID, Role: token.Role})
		}
		result, err := storage.RecaptureEmail(ctx, token.EnvironmentID, mux.Vars(r)["storage_key"], recipients, sourceUsername, domain)
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			w.Header().Set("Retry-After", "1")
			jsonError(w, http.StatusServiceUnavailable, "message copy timed out; inspect the inbox before retrying")
			return
		}
		if ctx.Err() != nil {
			return
		}
		if err != nil && !sourceWriteAuthorized(r, token) {
			jsonError(w, http.StatusUnauthorized, "invalid service credential")
			return
		}
		if err != nil {
			switch {
			case errors.Is(err, storage.ErrRecordNotFound):
				sourceNotFound(w)
			case errors.Is(err, storage.ErrEnvironmentNotFound):
				jsonError(w, http.StatusUnauthorized, "invalid service credential")
			case errors.Is(err, storage.ErrEmailRecaptureChanged):
				jsonError(w, http.StatusConflict, "source message changed; retry")
			case errors.Is(err, storage.ErrEmailRecaptureUnavailable):
				jsonError(w, http.StatusServiceUnavailable, "message copy is unavailable")
			case errors.Is(err, storage.ErrInvalidEmailRecapture):
				jsonError(w, http.StatusBadRequest, "invalid message copy")
			case errors.Is(err, storage.ErrEmailBatchTooLarge):
				jsonError(w, http.StatusRequestEntityTooLarge, "message copy exceeds limits")
			default:
				sourceInternalError(w, "message")
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-MIM-DevLab-Capture-ID", result.ID)
		_ = json.NewEncoder(w).Encode(map[string]string{"id": "<" + result.MessageID + ">", "message": "Queued. Thank you."})
	})
}
