package sendgrid

import (
	"encoding/hex"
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

func prepareDynamicPersonalizations(msg *mailSendRequest, replies []address, template *storage.EmailTemplate, layout *mailtemplate.Definition) ([]preparedPersonalization, error) {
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
		rendered, err := mailtemplate.RenderWithLayout(template.Definition(), layout, p.DynamicTemplateData)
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
