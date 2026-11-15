package postmark

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"time"

	"github.com/coreydaley/messagepit/internal/mailadapter"
	"github.com/coreydaley/messagepit/internal/serviceauth"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
)

// clientEmailStream is a local transactional stream, not a remote server.
type clientEmailStream struct {
	ID, Name, Description, MessageStreamType string
	ServerID                                 int64
	CreatedAt, UpdatedAt                     string
	ArchivedAt, ExpectedPurgeDate            *string
	Archived                                 bool // Local extension; legacy archive times may be unknown.
	SubscriptionManagementConfiguration      struct{ UnsubscribeHandlingType string }
}

func clientStreamView(stream storage.EmailStream, serverID int64) clientEmailStream {
	view := clientEmailStream{
		ID: stream.ID, Name: stream.Name, Description: stream.Description,
		MessageStreamType: "Transactional", ServerID: serverID, Archived: stream.Archived,
		CreatedAt: stream.Created.UTC().Format(time.RFC3339Nano),
		UpdatedAt: stream.Updated.UTC().Format(time.RFC3339Nano),
	}
	if stream.ArchivedAt != nil {
		value := stream.ArchivedAt.UTC().Format(time.RFC3339Nano)
		view.ArchivedAt = &value
	}
	view.SubscriptionManagementConfiguration.UnsubscribeHandlingType = "None"
	return view
}

// Older archived streams can lack a timestamp. Returning null would tell
// clients that rely on ArchivedAt that the stream is active.
func clientStreamRepresentable(w http.ResponseWriter, stream storage.EmailStream) bool {
	if stream.Archived && stream.ArchivedAt == nil {
		reject(w, http.StatusConflict, 101, "Archive time is unknown; restore the stream before using this client")
		return false
	}
	return true
}

// clientStreamsSnapshot rechecks scope and the small stream set before a read.
func clientStreamsSnapshot(w http.ResponseWriter, r *http.Request, token storage.ServiceToken) ([]storage.EmailStream, int64, bool) {
	items, readErr := storage.ListEmailStreams(r.Context(), token.EnvironmentID)
	serverID, idErr := storage.EmailClientServerID(r.Context(), token.EnvironmentID)
	var current []storage.EmailStream
	var currentID int64
	var currentErr, currentIDErr error
	if readErr == nil && idErr == nil {
		current, currentErr = storage.ListEmailStreams(r.Context(), token.EnvironmentID)
		currentID, currentIDErr = storage.EmailClientServerID(r.Context(), token.EnvironmentID)
	}
	credential, authErr := readCredential(r)
	if clientAccessStopped(w, r) {
		return nil, 0, false
	}
	if authErr != nil || credential.ID != token.ID || credential.EnvironmentID != token.EnvironmentID {
		status, _ := serviceauth.CaptureError(serviceauth.ErrUnauthorized)
		reject(w, status, 10, "Invalid service credential or environment")
		return nil, 0, false
	}
	if readErr != nil || idErr != nil || currentErr != nil || currentIDErr != nil {
		reject(w, http.StatusInternalServerError, 101, "Unable to read local streams")
		return nil, 0, false
	}
	if serverID != currentID || !reflect.DeepEqual(items, current) {
		reject(w, http.StatusConflict, 101, "Streams changed while reading; retry")
		return nil, 0, false
	}
	return items, serverID, true
}

func streamFromItems(items []storage.EmailStream, id string) (storage.EmailStream, bool) {
	for _, stream := range items {
		if stream.ID == id {
			return stream, true
		}
	}
	return storage.EmailStream{}, false
}

func ListClientEmailStreams(w http.ResponseWriter, r *http.Request) {
	withScopedClientAccess(w, r, false, func(token storage.ServiceToken, r *http.Request) {
		values, err := url.ParseQuery(r.URL.RawQuery)
		typeFilter, includeArchived := "all", false
		seen := map[string]bool{}
		for key, entries := range values {
			name := strings.ToLower(key)
			if seen[name] || len(entries) != 1 {
				err = errors.New("invalid query")
				break
			}
			seen[name] = true
			switch name {
			case "messagestreamtype":
				typeFilter = strings.ToLower(entries[0])
				if typeFilter != "all" && typeFilter != "transactional" && typeFilter != "inbound" && typeFilter != "broadcasts" {
					err = errors.New("invalid type")
				}
			case "includearchivedstreams":
				if strings.EqualFold(entries[0], "true") {
					includeArchived = true
				} else if !strings.EqualFold(entries[0], "false") {
					err = errors.New("invalid archive filter")
				}
			default:
				err = errors.New("invalid query")
			}
		}
		if err != nil {
			reject(w, http.StatusUnprocessableEntity, 1221, "Invalid stream filter")
			return
		}
		items, serverID, ok := clientStreamsSnapshot(w, r, token)
		if !ok {
			return
		}
		views := []clientEmailStream{}
		if typeFilter == "all" || typeFilter == "transactional" {
			for _, stream := range items {
				if !stream.Archived || includeArchived {
					if !clientStreamRepresentable(w, stream) {
						return
					}
					views = append(views, clientStreamView(stream, serverID))
				}
			}
		}
		respond(w, http.StatusOK, struct {
			MessageStreams []clientEmailStream
			TotalCount     int
		}{views, len(views)})
	})
}

func GetClientEmailStream(w http.ResponseWriter, r *http.Request) {
	withScopedClientAccess(w, r, false, func(token storage.ServiceToken, r *http.Request) {
		if r.URL.RawQuery != "" {
			reject(w, http.StatusUnprocessableEntity, 300, "Invalid stream query")
			return
		}
		items, serverID, ok := clientStreamsSnapshot(w, r, token)
		if !ok {
			return
		}
		stream, found := streamFromItems(items, mux.Vars(r)["stream"])
		if !found {
			reject(w, http.StatusUnprocessableEntity, 1226, "Local stream not found")
			return
		}
		if !clientStreamRepresentable(w, stream) {
			return
		}
		respond(w, http.StatusOK, clientStreamView(stream, serverID))
	})
}

type clientStreamInput struct {
	ID, Name, Description, MessageStreamType *string
	SubscriptionManagementConfiguration      *struct{ UnsubscribeHandlingType string }
}

func parseClientStreamInput(w http.ResponseWriter, r *http.Request) (*clientStreamInput, map[string]json.RawMessage, bool) {
	data, ok := readClientTemplateJSON(w, r)
	if !ok {
		return nil, nil, false
	}
	var input *clientStreamInput
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || input == nil {
		reject(w, http.StatusUnprocessableEntity, 300, "Invalid stream fields")
		return nil, nil, false
	}
	var raw map[string]json.RawMessage
	if json.Unmarshal(data, &raw) != nil {
		reject(w, http.StatusUnprocessableEntity, 300, "Invalid stream fields")
		return nil, nil, false
	}
	fields := make(map[string]json.RawMessage, len(raw))
	for key, value := range raw {
		fields[mailadapter.FoldCase(key)] = value
	}
	if input.SubscriptionManagementConfiguration != nil && !strings.EqualFold(input.SubscriptionManagementConfiguration.UnsubscribeHandlingType, "none") {
		reject(w, http.StatusUnprocessableEntity, 1239, "Only local transactional streams are supported")
		return nil, nil, false
	}
	return input, fields, true
}

func rejectClientStreamWrite(w http.ResponseWriter, r *http.Request, err error, creating bool) {
	if clientAccessStopped(w, r) {
		return
	}
	switch {
	case errors.Is(err, storage.ErrEnvironmentNotFound), errors.Is(err, storage.ErrInvalidToken):
		status, _ := serviceauth.CaptureError(serviceauth.ErrUnauthorized)
		reject(w, status, 10, "Invalid service credential or environment")
	case errors.Is(err, storage.ErrEmailStreamNotFound):
		reject(w, http.StatusUnprocessableEntity, 1226, "Local stream not found")
	case errors.Is(err, storage.ErrEmailStreamDefault):
		reject(w, http.StatusUnprocessableEntity, 1229, "The default stream cannot be archived")
	case errors.Is(err, storage.ErrEmailStreamLimit):
		reject(w, http.StatusUnprocessableEntity, 1225, "Local stream limit reached")
	case errors.Is(err, storage.ErrEmailStreamConflict) && creating:
		reject(w, http.StatusUnprocessableEntity, 1230, "Local stream ID already exists")
	case errors.Is(err, storage.ErrEmailStreamConflict):
		reject(w, http.StatusConflict, 101, "Stream changed; reload and retry")
	case errors.Is(err, storage.ErrInvalidEmailStream):
		reject(w, http.StatusUnprocessableEntity, 300, "Invalid stream fields")
	default:
		reject(w, http.StatusInternalServerError, 101, "Unable to change local stream")
	}
}

func clientStreamServerID(w http.ResponseWriter, r *http.Request, token storage.ServiceToken) (int64, bool) {
	id, err := storage.EmailClientServerID(r.Context(), token.EnvironmentID)
	if err != nil {
		if !recheckClientTemplateWriter(w, r, token) {
			return 0, false
		}
		rejectClientStreamWrite(w, r, err, false)
		return 0, false
	}
	return id, true
}

func CreateClientEmailStream(w http.ResponseWriter, r *http.Request) {
	withScopedClientAccess(w, r, true, func(token storage.ServiceToken, r *http.Request) {
		input, _, ok := parseClientStreamInput(w, r)
		if !ok {
			return
		}
		if input.ID == nil || *input.ID == "" {
			reject(w, http.StatusUnprocessableEntity, 1222, "Stream ID is required")
			return
		}
		if !storage.ValidEmailStreamID(*input.ID) {
			reject(w, http.StatusUnprocessableEntity, 1227, "Invalid stream ID")
			return
		}
		if strings.HasPrefix(strings.ToLower(*input.ID), "pm-") {
			reject(w, http.StatusUnprocessableEntity, 1233, "Reserved stream ID")
			return
		}
		if input.Name == nil || *input.Name == "" {
			reject(w, http.StatusUnprocessableEntity, 1223, "Stream name is required")
			return
		}
		if len(*input.Name) > 200 {
			reject(w, http.StatusUnprocessableEntity, 1224, "Stream name is too long")
			return
		}
		if input.Description != nil && len(*input.Description) > 1000 {
			reject(w, http.StatusUnprocessableEntity, 1231, "Stream description is too long")
			return
		}
		if input.MessageStreamType == nil || !strings.EqualFold(*input.MessageStreamType, "Transactional") {
			reject(w, http.StatusUnprocessableEntity, 1221, "Only local transactional streams are supported")
			return
		}
		serverID, ok := clientStreamServerID(w, r, token)
		if !ok {
			return
		}
		stream := storage.EmailStream{ID: *input.ID, Name: *input.Name}
		if input.Description != nil {
			stream.Description = *input.Description
		}
		stream, err := storage.CreateEmailStream(r.Context(), token.EnvironmentID, stream)
		if err != nil {
			rejectClientStreamWrite(w, r, err, true)
			return
		}
		respond(w, http.StatusOK, clientStreamView(stream, serverID))
	})
}

func UpdateClientEmailStream(w http.ResponseWriter, r *http.Request) {
	withScopedClientAccess(w, r, true, func(token storage.ServiceToken, r *http.Request) {
		input, fields, ok := parseClientStreamInput(w, r)
		if !ok {
			return
		}
		if len(fields) == 0 || fields["ID"] != nil || fields["MESSAGESTREAMTYPE"] != nil {
			reject(w, http.StatusUnprocessableEntity, 300, "Unsupported stream change")
			return
		}
		if raw, present := fields["NAME"]; present && (input.Name == nil || string(raw) == "null" || *input.Name == "") {
			reject(w, http.StatusUnprocessableEntity, 1223, "Stream name is required")
			return
		}
		if input.Name != nil && len(*input.Name) > 200 {
			reject(w, http.StatusUnprocessableEntity, 1224, "Stream name is too long")
			return
		}
		if input.Description != nil && len(*input.Description) > 1000 {
			reject(w, http.StatusUnprocessableEntity, 1231, "Stream description is too long")
			return
		}
		serverID, ok := clientStreamServerID(w, r, token)
		if !ok {
			return
		}
		stream, err := storage.GetEmailStream(r.Context(), token.EnvironmentID, mux.Vars(r)["stream"])
		if err != nil {
			if !recheckClientTemplateWriter(w, r, token) {
				return
			}
			rejectClientStreamWrite(w, r, err, false)
			return
		}
		if stream.Archived && stream.ArchivedAt == nil {
			if !recheckClientTemplateWriter(w, r, token) || !clientStreamRepresentable(w, stream) {
				return
			}
		}
		if input.Name != nil {
			stream.Name = *input.Name
		}
		if _, present := fields["DESCRIPTION"]; present {
			stream.Description = ""
			if input.Description != nil {
				stream.Description = *input.Description
			}
		}
		stream, err = storage.UpdateEmailStream(r.Context(), token.EnvironmentID, stream)
		if err != nil {
			rejectClientStreamWrite(w, r, err, false)
			return
		}
		respond(w, http.StatusOK, clientStreamView(stream, serverID))
	})
}

func ArchiveClientEmailStream(w http.ResponseWriter, r *http.Request) {
	changeClientStreamArchive(w, r, true)
}
func UnarchiveClientEmailStream(w http.ResponseWriter, r *http.Request) {
	changeClientStreamArchive(w, r, false)
}

func changeClientStreamArchive(w http.ResponseWriter, r *http.Request, archive bool) {
	withScopedClientAccess(w, r, true, func(token storage.ServiceToken, r *http.Request) {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1024))
		if clientAccessStopped(w, r) {
			return
		}
		if err != nil {
			reject(w, http.StatusUnprocessableEntity, 300, "Invalid archive request")
			return
		}
		if len(bytes.TrimSpace(body)) != 0 {
			var empty map[string]json.RawMessage
			if json.Unmarshal(body, &empty) != nil || empty == nil || len(empty) != 0 {
				reject(w, http.StatusUnprocessableEntity, 300, "Invalid archive request")
				return
			}
		}
		serverID, ok := clientStreamServerID(w, r, token)
		if !ok {
			return
		}
		stream, err := storage.GetEmailStream(r.Context(), token.EnvironmentID, mux.Vars(r)["stream"])
		if err != nil {
			if !recheckClientTemplateWriter(w, r, token) {
				return
			}
			rejectClientStreamWrite(w, r, err, false)
			return
		}
		if archive && stream.Archived && stream.ArchivedAt == nil {
			if !recheckClientTemplateWriter(w, r, token) || !clientStreamRepresentable(w, stream) {
				return
			}
		}
		stream.Archived = archive
		stream, err = storage.UpdateEmailStream(r.Context(), token.EnvironmentID, stream)
		if err != nil {
			rejectClientStreamWrite(w, r, err, false)
			return
		}
		respond(w, http.StatusOK, clientStreamView(stream, serverID))
	})
}
