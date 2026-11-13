package oursms

import (
	"net/http"
	"strings"

	"github.com/coreydaley/messagepit/internal/mailadapter"
	"github.com/coreydaley/messagepit/internal/serviceauth"
)

// CreateMIMMessage captures the SMS shape used by the inspected MIM clients.
func CreateMIMMessage(w http.ResponseWriter, r *http.Request) {
	token, ok := prepareSMSRequest(w, r, serviceauth.APIKey)
	if !ok {
		return
	}
	var message struct {
		Body    string `json:"msg"`
		Numbers string `json:"numbers"`
	}
	if !decodeSMSRequest(w, r, &message) {
		return
	}
	if strings.Count(message.Numbers, ",") >= maxDestinations {
		mailadapter.JSONError(w, http.StatusBadRequest, "too many SMS destinations")
		return
	}
	captureSMSBatch(w, r, token, "", strings.Split(message.Numbers, ","), message.Body)
}
