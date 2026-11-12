package apiv1

import (
	"net/http"

	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/thumbnail"
	"github.com/gorilla/mux"
)

const maxPreviewImageBytes = 2 << 20

// EnvironmentCIDImage returns a bounded raster part for an authorized message.
func EnvironmentCIDImage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	id, ok := scopedRecord(w, r)
	if !ok {
		return
	}
	part, err := storage.GetAttachmentPartContext(r.Context(), id, mux.Vars(r)["partID"])
	if err != nil {
		fourOFour(w)
		return
	}
	status := http.StatusOK
	contentType := ""
	switch {
	case part.ContentID == "":
		status = http.StatusNotFound
	case len(part.Content) > maxPreviewImageBytes:
		status = http.StatusRequestEntityTooLarge
	default:
		contentType = thumbnail.ImageContentType(part.Content)
		if contentType == "" {
			status = http.StatusUnsupportedMediaType
		}
	}
	if !recheckScopedRecord(w, r) {
		return
	}
	if status != http.StatusOK {
		http.Error(w, http.StatusText(status), status)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", "attachment")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(part.Content)
}
