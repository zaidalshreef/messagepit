package mailgun

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/mail"
	"reflect"
	"strings"
	"unicode/utf8"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/inboundemail"
	"github.com/coreydaley/messagepit/internal/mimeparser"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/gorilla/mux"
	"github.com/jhillyerd/enmime/v2"
	"golang.org/x/net/http/httpguts"
)

const (
	maxSourceStoredBytes = inboundemail.MaxRawBytes + (1 << 20)
	maxSourceHeaderBytes = 1 << 20
	maxSourceBodyBytes   = 8 << 20
	maxSourceJSONBytes   = 48 << 20
)

var errSourceTooLarge = errors.New("stored message exceeds read limits")

func boundedSourceRaw(r *http.Request, environmentID, id string) ([]byte, error) {
	if config.WorkspaceEnabled() {
		return storage.ReadIncomingEmailSource(r.Context(), environmentID, id)
	}
	declared, err := storage.StandaloneEmailDeclaredSize(r.Context(), id)
	if err != nil {
		return nil, err
	}
	if declared > inboundemail.MaxRawBytes {
		return nil, errSourceTooLarge
	}
	reader, stored, err := storage.OpenStandaloneEmailReader(r.Context(), id)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	if stored < 0 || stored > maxSourceStoredBytes {
		return nil, errSourceTooLarge
	}
	raw, err := io.ReadAll(io.LimitReader(reader, inboundemail.MaxRawBytes+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > inboundemail.MaxRawBytes {
		return nil, errSourceTooLarge
	}
	after, err := storage.StandaloneEmailDeclaredSize(r.Context(), id)
	if err != nil {
		return nil, err
	}
	if declared != after || int64(len(raw)) != declared {
		return nil, errors.New("stored message length changed or is invalid")
	}
	return raw, r.Context().Err()
}

// sourceHeaders preserves the stored header order and repeated fields. It
// unfolds continuations; invalid UTF-8 is rejected instead of being replaced.
func sourceHeaders(raw []byte) ([][]string, error) {
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 4096), maxSourceHeaderBytes)
	headers := make([][]string, 0)
	total := 0
	terminated := false
	for scanner.Scan() {
		line := scanner.Text()
		total += len(line) + 1
		if total > maxSourceHeaderBytes || !utf8.ValidString(line) {
			return nil, errSourceTooLarge
		}
		if line == "" {
			terminated = true
			break
		}
		if line[0] == ' ' || line[0] == '\t' {
			if len(headers) == 0 {
				return nil, errors.New("invalid MIME header continuation")
			}
			headers[len(headers)-1][1] += " " + strings.TrimSpace(line)
			continue
		}
		name, value, ok := strings.Cut(line, ":")
		if !ok || !httpguts.ValidHeaderFieldName(name) || !httpguts.ValidHeaderFieldValue(value) || len(headers) >= 2000 {
			return nil, errors.New("invalid MIME header")
		}
		headers = append(headers, []string{name, strings.TrimSpace(value)})
	}
	if scanner.Err() != nil {
		return nil, errSourceTooLarge
	}
	if !terminated {
		return nil, errors.New("invalid MIME headers")
	}
	return headers, nil
}

func makeSourceDetail(raw []byte, source *storage.EmailCaptureSource) ([]byte, error) {
	headers, err := sourceHeaders(raw)
	if err != nil {
		return nil, err
	}
	envelope, err := mimeparser.New().ReadEnvelope(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	generatedText := false
	for _, problem := range envelope.Errors {
		if problem != nil && problem.Severe {
			return nil, errors.New("unreadable MIME")
		}
		if problem != nil && problem.Name == enmime.ErrorPlainTextFromHTML {
			generatedText = true
		}
	}
	if len(envelope.Text)+len(envelope.HTML) > maxSourceBodyBytes {
		return nil, errSourceTooLarge
	}
	if !utf8.ValidString(envelope.Text) || !utf8.ValidString(envelope.HTML) {
		return nil, errors.New("unreadable MIME text")
	}
	from, err := mail.ParseAddress(envelope.GetHeader("From"))
	if err != nil {
		return nil, err
	}
	detail := map[string]any{
		"From": envelope.GetHeader("From"), "To": envelope.GetHeader("To"),
		"Subject": envelope.GetHeader("Subject"), "Message-Id": envelope.GetHeader("Message-Id"),
		"sender": from.Address, "recipients": strings.Join(source.Recipients, ", "),
		"message-headers": headers,
	}
	for _, name := range []string{"Content-Type", "Content-Transfer-Encoding", "Mime-Version"} {
		if value := envelope.GetHeader(name); value != "" {
			detail[name] = value
		}
	}
	if !generatedText && envelope.Text != "" {
		detail["body-plain"] = envelope.Text
	}
	if envelope.HTML != "" {
		detail["body-html"] = envelope.HTML
	}
	encoded, err := json.Marshal(detail)
	if err != nil {
		return nil, err
	}
	if len(encoded) > maxSourceJSONBytes {
		return nil, errSourceTooLarge
	}
	return encoded, nil
}

// GetStoredSourceMessage inspects a capture without marking it read.
func GetStoredSourceMessage(w http.ResponseWriter, r *http.Request) {
	withSourceRead(w, r, func(r *http.Request, token storage.ServiceToken, domain string) {
		id := mux.Vars(r)["storage_key"]
		source, readErr := storage.ReadEmailCaptureSource(r.Context(), token.EnvironmentID, sourceUsername, domain, id)
		var encoded []byte
		if readErr == nil {
			var raw []byte
			raw, readErr = boundedSourceRaw(r, token.EnvironmentID, id)
			if readErr == nil {
				encoded, readErr = makeSourceDetail(raw, source)
			}
		}
		if sourceReadStopped(w, r) {
			return
		}
		if !sourceReadAuthorized(r, token) {
			sourceNotFound(w)
			return
		}
		var current *storage.EmailCaptureSource
		var checkErr error
		if source != nil {
			current, checkErr = storage.ReadEmailCaptureSource(r.Context(), token.EnvironmentID, sourceUsername, domain, id)
		}
		if sourceReadStopped(w, r) {
			return
		}
		if !sourceReadAuthorized(r, token) || source != nil && errors.Is(checkErr, storage.ErrRecordNotFound) || source != nil && checkErr == nil && !reflect.DeepEqual(source, current) {
			sourceNotFound(w)
			return
		}
		if errors.Is(readErr, storage.ErrRecordNotFound) {
			sourceNotFound(w)
			return
		}
		if errors.Is(readErr, errSourceTooLarge) || errors.Is(readErr, inboundemail.ErrTooLarge) {
			jsonError(w, http.StatusRequestEntityTooLarge, "message exceeds read limits")
			return
		}
		if readErr != nil || checkErr != nil {
			sourceInternalError(w, "message")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(encoded)
	})
}
