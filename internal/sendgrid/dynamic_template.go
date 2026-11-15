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
	var headerPlan *mailtemplate.HeaderFields
	hasTemplate := false
	for _, reply := range replies {
		if strings.Contains(reply.Email, "{{") || strings.Contains(reply.Name, "{{") {
			hasTemplate = true
			break
		}
	}
	if hasTemplate {
		fields := make([]string, 0, 2*len(replies))
		for _, reply := range replies {
			fields = append(fields, reply.Email, reply.Name)
		}
		var err error
		headerPlan, err = mailtemplate.CompileHeaderFields(fields)
		if err != nil {
			return nil, errors.New("invalid reply-to template")
		}
	} else if err := validateReplyAddresses(replies); err != nil {
		return nil, err
	}
	prepared := make([]preparedPersonalization, len(msg.Personalizations))
	remaining := storage.MaxEmailBatchBytes
	for i, p := range msg.Personalizations {
		rendered, err := mailtemplate.RenderWithLayout(template.Definition(), layout, p.DynamicTemplateData)
		if err != nil {
			return nil, fmt.Errorf("personalizations[%d].dynamic_template_data or rendered template is invalid", i)
		}
		weight := len(rendered.Subject) + len(rendered.Text) + len(rendered.HTML)
		perRecipient := remaining / len(p.To)
		if weight > perRecipient {
			return nil, errExpandedPersonalization
		}
		personalReplies := replies
		if headerPlan != nil {
			fields, err := headerPlan.Render(p.DynamicTemplateData, perRecipient-weight)
			if errors.Is(err, mailtemplate.ErrOutputLimit) {
				return nil, errExpandedPersonalization
			}
			if err != nil || len(fields) != 2*len(replies) {
				return nil, fmt.Errorf("personalizations[%d].reply_to or template data is invalid", i)
			}
			personalReplies = make([]address, len(replies))
			for j := range replies {
				personalReplies[j] = address{Email: fields[2*j], Name: fields[2*j+1]}
			}
			if err := validateReplyAddresses(personalReplies); err != nil {
				return nil, fmt.Errorf("personalizations[%d].%s", i, err)
			}
		}
		for _, reply := range personalReplies {
			weight += len(reply.Email) + len(reply.Name)
		}
		if weight > perRecipient {
			return nil, errExpandedPersonalization
		}
		remaining -= weight * len(p.To)
		prepared[i].subject, prepared[i].replies = rendered.Subject, personalReplies
		if rendered.Text != "" {
			prepared[i].content = append(prepared[i].content, content{Type: "text/plain; charset=UTF-8", Value: rendered.Text})
		}
		if rendered.HTML != "" {
			prepared[i].content = append(prepared[i].content, content{Type: "text/html; charset=UTF-8", Value: rendered.HTML})
		}
	}
	return prepared, nil
}
