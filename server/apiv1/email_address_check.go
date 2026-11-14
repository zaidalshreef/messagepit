package apiv1

import (
	"encoding/json"
	"io"
	"net/http"
	"net/mail"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/access"
	"github.com/coreydaley/messagepit/internal/qa"
)

const (
	maxAddressCheckBytes = 128 << 10
	maxAddressChecks     = 100
	maxAddressBytes      = 1024
)

// EnvironmentEmailAddressCheck checks address-header syntax without contacting
// a destination or saving the submitted addresses.
func EnvironmentEmailAddressCheck(w http.ResponseWriter, r *http.Request) {
	environment, ok := environmentForRequest(w, r, access.ReadMessages)
	if ok {
		checkEmailAddresses(w, r, environment.ID)
	}
}

// StandaloneEmailAddressCheck exposes the same check in standalone mode.
func StandaloneEmailAddressCheck(w http.ResponseWriter, r *http.Request) {
	if config.WorkspaceEnabled() {
		http.NotFound(w, r)
		return
	}
	checkEmailAddresses(w, r, "")
}

func checkEmailAddresses(w http.ResponseWriter, r *http.Request, environmentID string) {
	w.Header().Set("Cache-Control", "no-store")
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxAddressCheckBytes))
	if err != nil || qa.ValidateStrictJSON(r.Context(), data, maxAddressCheckBytes) != nil {
		http.Error(w, "Invalid address check", http.StatusBadRequest)
		return
	}
	fields, ok := templateObject(data, "addresses")
	if !ok || len(fields) != 1 {
		http.Error(w, "Invalid address check", http.StatusBadRequest)
		return
	}
	var addresses []*string
	if json.Unmarshal(fields["addresses"], &addresses) != nil || len(addresses) == 0 || len(addresses) > maxAddressChecks {
		http.Error(w, "Invalid address check", http.StatusBadRequest)
		return
	}
	results := make([]bool, len(addresses))
	for i, address := range addresses {
		if address == nil || len(*address) > maxAddressBytes {
			http.Error(w, "Invalid address check", http.StatusBadRequest)
			return
		}
		if utf8.ValidString(*address) && !strings.ContainsFunc(*address, unicode.IsControl) {
			_, err := mail.ParseAddress(*address)
			results[i] = err == nil
		}
	}
	if environmentID != "" && !recheckEnvironmentRead(w, r, environmentID) {
		return
	}
	groupJSON(w, http.StatusOK, struct {
		Results []bool `json:"results"`
	}{Results: results})
}
