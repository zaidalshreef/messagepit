package sendgrid

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/coreydaley/messagepit/internal/mailtemplate"
	"github.com/coreydaley/messagepit/internal/storage"
)

func validDynamicTemplateID(id string) bool {
	if len(id) != 34 || !strings.HasPrefix(id, "d-") {
		return false
	}
	_, err := hex.DecodeString(id[2:])
	return err == nil
}

// Go's JSON decoder accepts case variants of struct fields. Reject ambiguous
// outer fields while retaining case-sensitive variable names inside the model.
func uniqueDynamicObject(data []byte) bool {
	decoder := json.NewDecoder(bytes.NewReader(data))
	if start, err := decoder.Token(); err != nil || start != json.Delim('{') {
		return false
	}
	seen := map[string]bool{}
	for decoder.More() {
		field, err := decoder.Token()
		name, ok := field.(string)
		key := strings.ToLower(name)
		if err != nil || !ok || seen[key] {
			return false
		}
		seen[key] = true
		var value json.RawMessage
		if decoder.Decode(&value) != nil {
			return false
		}
	}
	end, err := decoder.Token()
	return err == nil && end == json.Delim('}')
}

func uniqueDynamicRequest(data []byte) bool {
	if !uniqueDynamicObject(data) {
		return false
	}
	var root struct {
		Personalizations []json.RawMessage `json:"personalizations"`
	}
	if json.Unmarshal(data, &root) != nil {
		return false
	}
	for _, item := range root.Personalizations {
		if !uniqueDynamicObject(item) {
			return false
		}
	}
	return true
}

func prepareDynamicPersonalizations(msg *mailSendRequest, replies []address, template *storage.EmailTemplate) ([]preparedPersonalization, error) {
	if err := validateReplyAddresses(replies); err != nil {
		return nil, err
	}
	for _, reply := range replies {
		if strings.Contains(reply.Email, "{{") || strings.Contains(reply.Name, "{{") {
			return nil, errors.New("template variables in reply-to are not supported")
		}
	}
	prepared := make([]preparedPersonalization, len(msg.Personalizations))
	remaining := storage.MaxEmailBatchBytes
	for i, p := range msg.Personalizations {
		rendered, err := mailtemplate.Render(template.Definition(), p.DynamicTemplateData)
		if err != nil {
			return nil, fmt.Errorf("personalizations[%d].dynamic_template_data or rendered template is invalid", i)
		}
		weight := len(rendered.Subject) + len(rendered.Text) + len(rendered.HTML)
		for _, reply := range replies {
			weight += len(reply.Email) + len(reply.Name)
		}
		if weight > remaining/len(p.To) {
			return nil, errExpandedPersonalization
		}
		remaining -= weight * len(p.To)
		prepared[i].subject, prepared[i].replies = rendered.Subject, replies
		if rendered.Text != "" {
			prepared[i].content = append(prepared[i].content, content{Type: "text/plain; charset=UTF-8", Value: rendered.Text})
		}
		if rendered.HTML != "" {
			prepared[i].content = append(prepared[i].content, content{Type: "text/html; charset=UTF-8", Value: rendered.HTML})
		}
	}
	return prepared, nil
}
