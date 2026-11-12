package apiv1

import (
	"errors"
	"io"
	"net/http"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
	"github.com/gorilla/mux"
)

// EnvironmentWebhookBody downloads the original body of an authorized webhook.
func EnvironmentWebhookBody(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	id, ok := scopedRecord(w, r)
	if !ok {
		return
	}
	downloadWebhookBody(w, r, id, func() bool { return recheckScopedRecord(w, r) })
}

// GetWebhookBody downloads the original body through the standalone mailbox.
func GetWebhookBody(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	downloadWebhookBody(w, r, mux.Vars(r)["id"], func() bool {
		if !config.LocalAuth {
			if r.Context().Err() != nil {
				http.NotFound(w, r)
				return false
			}
			return true
		}
		principal, ok := websession.CurrentPrincipal(r.Context())
		if !ok || !principal.Admin || principal.Issuer != websession.LocalIssuer || !currentEnvironmentIdentity(r.Context(), "", access.ReadMessages) {
			http.NotFound(w, r)
			return false
		}
		return true
	})
}

func downloadWebhookBody(w http.ResponseWriter, r *http.Request, id string, authorize func() bool) {
	message, err := storage.GetWebhookContext(r.Context(), id)
	if !authorize() {
		return
	}
	if err != nil {
		if errors.Is(err, storage.ErrUnreadableCapture) {
			groupError(w, err)
		} else {
			fourOFour(w)
		}
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="webhook-body.bin"`)
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = io.WriteString(w, message.Body)
}
