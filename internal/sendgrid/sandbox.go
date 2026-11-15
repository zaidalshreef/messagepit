package sendgrid

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/mailadapter"
	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/storage"
)

func supportedValidationMailSettings(raw json.RawMessage) bool {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return false
	}
	for name := range fields {
		if _, recognized := suppressionBypassSetting(name); config.WorkspaceEnabled() && recognized {
			continue
		}
		if !strings.EqualFold(name, "bcc") && !strings.EqualFold(name, "sandbox_mode") {
			return false
		}
	}
	return true
}

// validationOnlyMailSettings recognizes the supported sandbox setting without
// implying that the adapter implements other provider mail settings.
func validationOnlyMailSettings(raw json.RawMessage, requested bool) (bool, error) {
	if len(raw) == 0 {
		return requested, nil
	}
	if !uniqueRequestObject(raw) {
		return false, errors.New("mail_settings must be an object with unique fields")
	}
	var settings struct {
		Sandbox   json.RawMessage `json:"sandbox_mode"`
		SpamCheck json.RawMessage `json:"spam_check"`
	}
	if err := json.Unmarshal(raw, &settings); err != nil {
		return false, errors.New("invalid mail_settings")
	}
	if len(settings.SpamCheck) != 0 {
		return false, errors.New("mail_settings.spam_check is not supported")
	}
	if len(settings.Sandbox) == 0 {
		if requested && !supportedValidationMailSettings(raw) {
			return false, errors.New("other mail_settings are not supported with validation-only requests")
		}
		return requested, nil
	}
	if !uniqueRequestObject(settings.Sandbox) {
		return false, errors.New("sandbox_mode must be an object with unique fields")
	}
	var sandbox struct {
		Enable *bool `json:"enable"`
	}
	var sandboxFields map[string]json.RawMessage
	if json.Unmarshal(settings.Sandbox, &sandbox) != nil || json.Unmarshal(settings.Sandbox, &sandboxFields) != nil || sandbox.Enable == nil || len(sandboxFields) != 1 {
		return false, errors.New("sandbox_mode requires a boolean enable field")
	}
	if *sandbox.Enable || requested {
		if !supportedValidationMailSettings(raw) {
			return false, errors.New("other mail_settings are not supported with sandbox_mode")
		}
	}
	return *sandbox.Enable || requested, nil
}

func respondValidationOnly(w http.ResponseWriter, r *http.Request, original storage.ServiceToken) {
	if original.EnvironmentID != "" {
		current, err := serviceauth.Bearer(r)
		if err == nil && (current.ID != original.ID || current.EnvironmentID != original.EnvironmentID) {
			err = serviceauth.ErrUnauthorized
		}
		if err != nil {
			status, message := serviceauth.CaptureError(err)
			jsonError(w, status, message)
			return
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set(mailadapter.ValidatedHeader, "true")
	w.WriteHeader(http.StatusOK)
}
