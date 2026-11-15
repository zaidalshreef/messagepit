package twilio

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

type simulatedMedia struct {
	SID                 string  `json:"sid"`
	AccountSID          string  `json:"account_sid"`
	ParentSID           string  `json:"parent_sid"`
	ContentType         *string `json:"content_type"`
	DeclaredContentType *string `json:"declared_content_type,omitempty"`
	SourceURL           string  `json:"source_url"`
	DateCreated         string  `json:"date_created"`
	DateUpdated         string  `json:"date_updated"`
	URI                 string  `json:"uri"`
}

// IDs use each reference's original ordinal, which remains stable after deletion.
func simulatedMediaSID(messageID string, index int) string {
	key := "mim-devlab-sms-media/v1\x00" + messageID + "\x00" + strconv.Itoa(index)
	sum := sha256.Sum256([]byte(key))
	return "ME" + hex.EncodeToString(sum[:16])
}

func simulatedMediaBase(account, messageID string) string {
	return "/" + apiVersion + "/Accounts/" + url.PathEscape(account) + "/Messages/" + url.PathEscape(messageID) + "/Media"
}

func mediaForCapture(message storage.SMSMessage, account string, index int) simulatedMedia {
	sid := simulatedMediaSID(message.ID, message.MediaOrdinals[index])
	created := message.Created.UTC().Format(time.RFC1123Z)
	media := simulatedMedia{
		SID: sid, AccountSID: account, ParentSID: message.ID, SourceURL: message.MediaURLs[index],
		DateCreated: created, DateUpdated: created, URI: simulatedMediaBase(account, message.ID) + "/" + sid + ".json",
	}
	if index < len(message.DeclaredMediaContentTypes) {
		media.DeclaredContentType = &message.DeclaredMediaContentTypes[index]
	}
	return media
}

func mediaIndex(message storage.SMSMessage, sid string) int {
	for index := range message.MediaURLs {
		if simulatedMediaSID(message.ID, message.MediaOrdinals[index]) == sid {
			return index
		}
	}
	return -1
}

func readMediaCapture(w http.ResponseWriter, r *http.Request) (storage.SMSMessage, bool) {
	message, ok := readCapturedSMS(w, r)
	if !ok {
		return storage.SMSMessage{}, false
	}
	if len(message.MediaOrdinals) != len(message.MediaURLs) {
		httpError(w, http.StatusInternalServerError, "unable to read media")
		return storage.SMSMessage{}, false
	}
	return message, true
}

// ListMedia returns local metadata for the captured URL references.
func ListMedia(w http.ResponseWriter, r *http.Request) {
	message, ok := readMediaCapture(w, r)
	if !ok {
		return
	}
	values, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		httpError(w, http.StatusBadRequest, "invalid media list parameters")
		return
	}
	for key, value := range values {
		if len(value) != 1 || (key != "Page" && key != "PageSize" && key != "DateCreated" && key != "DateCreated<" && key != "DateCreated>") {
			httpError(w, http.StatusBadRequest, "invalid media list parameters")
			return
		}
	}
	dates, err := parseSMSDateFilter(values, "DateCreated", beforeMidnight)
	if err != nil {
		httpError(w, http.StatusBadRequest, "invalid media list parameters")
		return
	}
	page, size := 0, 50
	if values.Has("Page") {
		page, err = strconv.Atoi(values.Get("Page"))
		if err != nil || page < 0 || page > 1_000_000 {
			httpError(w, http.StatusBadRequest, "invalid media list parameters")
			return
		}
	}
	if values.Has("PageSize") {
		size, err = strconv.Atoi(values.Get("PageSize"))
		if err != nil || size < 1 || size > 1000 {
			httpError(w, http.StatusBadRequest, "invalid media list parameters")
			return
		}
	}
	account := mux.Vars(r)["AccountSid"]
	base := simulatedMediaBase(account, message.ID) + ".json"
	pageURI := func(n int) string {
		query := dates.valuesFor("DateCreated")
		query.Set("Page", strconv.Itoa(n))
		query.Set("PageSize", strconv.Itoa(size))
		return base + "?" + query.Encode()
	}
	start := page * size
	items := make([]simulatedMedia, 0)
	count := len(message.MediaURLs)
	if !dates.matchesTime(message.Created) {
		count = 0
	}
	for i := start; i < count && i-start < size; i++ {
		items = append(items, mediaForCapture(message, account, i))
	}
	var next, previous *string
	if start+len(items) < count {
		uri := pageURI(page + 1)
		next = &uri
	}
	if page > 0 {
		uri := pageURI(page - 1)
		previous = &uri
	}
	w.Header().Set("X-MIM-DevLab-Simulation", "true")
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(struct {
		MediaList    []simulatedMedia `json:"media_list"`
		Page         int              `json:"page"`
		PageSize     int              `json:"page_size"`
		Start        int              `json:"start"`
		End          int              `json:"end"`
		URI          string           `json:"uri"`
		FirstPage    string           `json:"first_page_uri"`
		NextPage     *string          `json:"next_page_uri"`
		PreviousPage *string          `json:"previous_page_uri"`
	}{items, page, size, start, start + len(items) - 1, pageURI(page), pageURI(0), next, previous})
}

// FetchMedia returns metadata for one captured URL reference.
func FetchMedia(w http.ResponseWriter, r *http.Request) {
	message, ok := readMediaCapture(w, r)
	if !ok {
		return
	}
	if r.URL.RawQuery != "" {
		httpError(w, http.StatusBadRequest, "invalid media parameters")
		return
	}
	vars := mux.Vars(r)
	index := mediaIndex(message, vars["MediaSid"])
	if index < 0 {
		twilioError(w, http.StatusNotFound, 20404, "The requested resource was not found")
		return
	}
	w.Header().Set("X-MIM-DevLab-Simulation", "true")
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(mediaForCapture(message, vars["AccountSid"], index))
}

// FetchMediaContent makes clear that reference capture does not store bytes.
func FetchMediaContent(w http.ResponseWriter, r *http.Request) {
	message, ok := readMediaCapture(w, r)
	if !ok {
		return
	}
	if r.URL.RawQuery != "" {
		httpError(w, http.StatusBadRequest, "invalid media parameters")
		return
	}
	if mediaIndex(message, mux.Vars(r)["MediaSid"]) < 0 {
		twilioError(w, http.StatusNotFound, 20404, "The requested resource was not found")
		return
	}
	w.Header().Set("X-MIM-DevLab-Simulation", "true")
	httpError(w, http.StatusNotImplemented, "media content is not stored")
}
