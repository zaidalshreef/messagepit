package apiv1

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/thumbnail"
	"github.com/gorilla/mux"
)

const (
	thumbWidth  = 180
	thumbHeight = 120
)

// Thumbnail returns a thumbnail image for an attachment (images only).
func Thumbnail(w http.ResponseWriter, r *http.Request) {
	// swagger:route GET /api/v1/message/{ID}/part/{PartID}/thumb message ThumbnailParams
	//
	// # Get an attachment image thumbnail
	//
	// This returns a 180x120 JPEG thumbnail. Smaller images are padded; unsupported images return a blank image.
	//
	// The ID can be set to `latest` to return the latest message.
	//
	//	Produces:
	//	  - image/jpeg
	//
	//	Responses:
	//	  200: BinaryResponse
	//	  400: ErrorResponse

	vars := mux.Vars(r)
	attachment, err := storage.GetAttachmentPart(vars["id"], vars["partID"])
	if err != nil {
		httpError(w, err.Error())
		return
	}

	fileName := attachment.FileName
	if fileName == "" {
		fileName = attachment.ContentID
	}
	var input []byte
	if strings.HasPrefix(attachment.ContentType, "image/") {
		input = attachment.Content
	}
	data, err := thumbnail.Generate(input, thumbWidth, thumbHeight)
	if err != nil {
		http.Error(w, "Unable to create thumbnail", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Content-Disposition", "filename=\""+url.PathEscape(fileName)+"\"")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}
