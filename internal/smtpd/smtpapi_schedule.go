package smtpd

import (
	"context"
	"encoding/json"
	"errors"
	"net/mail"
	"net/textproto"
	"strings"
	"time"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/mailadapter"
	"github.com/coreydaley/messagepit/internal/mailaddress"
	"github.com/coreydaley/messagepit/internal/mailevents"
	"github.com/coreydaley/messagepit/internal/storage"
)

var errSMTPAPI = errors.New("invalid SMTP API header")

const maxSMTPAPIHeaderBytes = mailadapter.MaxJSONHeaderBytes

type smtpAPIOptions struct {
	batchID       string
	scheduled     bool
	globalDue     time.Time
	expanded      bool
	recipients    []*mail.Address
	due           []time.Time
	metadata      map[string]json.RawMessage
	substitutions []smtpAPISubstitution
	uniqueArgs    map[string]string
	bypassList    bool
}

type smtpAPISubstitution struct {
	values   map[string]string
	replacer *strings.Replacer
}

// parseSMTPAPI keeps category-only headers on their existing capture path.
func parseSMTPAPI(headers mail.Header, envelope []string, now time.Time, workspace bool) (smtpAPIOptions, error) {
	var options smtpAPIOptions
	fields, err := smtpAPIFields(headers)
	if err != nil {
		return options, err
	}
	if raw, present := fields["batch_id"]; present {
		if json.Unmarshal(raw, &options.batchID) != nil || options.batchID == "" || len(options.batchID) > 128 {
			return smtpAPIOptions{}, errSMTPAPI
		}
	}
	global, hasGlobal, err := mailadapter.ParseUnixSchedule(fields["send_at"], now)
	if err != nil {
		return options, errSMTPAPI
	}
	each, hasEach := fields["send_each_at"]
	_, hasTo := fields["to"]
	substitutions, hasSubstitutions := fields["sub"]
	if hasGlobal && hasEach {
		return options, errSMTPAPI
	}
	options.scheduled, options.globalDue, options.expanded = hasGlobal || hasEach, global, hasTo || hasEach || hasSubstitutions
	if workspace {
		options.bypassList, err = smtpAPISuppressionBypass(fields["filters"], options.scheduled || options.expanded || options.batchID != "")
		if err != nil {
			return options, err
		}
	}
	if !options.scheduled && !options.expanded && options.batchID == "" {
		return options, nil
	}
	// These fields affect routing or message transformation and cannot be
	// silently passed through as if the simulator applied them.
	for name := range fields {
		switch name {
		case "to", "send_at", "send_each_at", "batch_id", "category", "unique_args", "sub":
		case "filters":
			if !workspace {
				return options, errSMTPAPI
			}
		default:
			return options, errSMTPAPI
		}
	}
	if !options.expanded {
		return options, nil
	}
	recipients := envelope
	if hasTo {
		if json.Unmarshal(fields["to"], &recipients) != nil {
			return options, errSMTPAPI
		}
	}
	options.recipients, err = smtpExpandedRecipients(recipients)
	if err != nil {
		return options, err
	}
	options.due = make([]time.Time, len(recipients))
	for i := range options.due {
		options.due[i] = global
	}
	if hasEach {
		var items []json.RawMessage
		if json.Unmarshal(each, &items) != nil || len(items) != len(recipients) {
			return smtpAPIOptions{}, errSMTPAPI
		}
		for i, item := range items {
			due, present, err := mailadapter.ParseUnixSchedule(item, now)
			if err != nil || !present {
				return smtpAPIOptions{}, errSMTPAPI
			}
			options.due[i] = due
		}
	}
	if hasSubstitutions {
		var input map[string][]*string
		if json.Unmarshal(substitutions, &input) != nil || input == nil || len(input) > mailadapter.MaxSubstitutions {
			return smtpAPIOptions{}, errSMTPAPI
		}
		perRecipient := make([]map[string]string, len(recipients))
		for i := range perRecipient {
			perRecipient[i] = make(map[string]string, len(input))
		}
		for tag, values := range input {
			if tag == "" || len(values) != len(recipients) {
				return smtpAPIOptions{}, errSMTPAPI
			}
			for i, value := range values {
				if value == nil {
					return smtpAPIOptions{}, errSMTPAPI
				}
				perRecipient[i][tag] = *value
			}
		}
		options.substitutions = make([]smtpAPISubstitution, len(recipients))
		for i, values := range perRecipient {
			options.substitutions[i] = smtpAPISubstitution{values: values, replacer: mailadapter.LiteralReplacer(values)}
		}
		if rawArgs, ok := fields["unique_args"]; ok {
			args, err := smtpAPIStringArguments(rawArgs)
			if err != nil {
				return smtpAPIOptions{}, errSMTPAPI
			}
			options.uniqueArgs = args
		}
	}
	options.metadata = make(map[string]json.RawMessage, 2)
	for _, name := range []string{"category", "unique_args"} {
		if value, ok := fields[name]; ok {
			options.metadata[name] = value
		}
	}
	return options, nil
}

func smtpExpandedRecipients(recipients []string) ([]*mail.Address, error) {
	limit := config.SMTPMaxRecipients
	if limit == 0 {
		limit = 100
	}
	if limit > storage.MaxEmailBatchMessages {
		limit = storage.MaxEmailBatchMessages
	}
	if len(recipients) == 0 || len(recipients) > limit {
		return nil, errSMTPAPI
	}
	seen := make(map[string]bool, len(recipients))
	result := make([]*mail.Address, 0, len(recipients))
	for _, value := range recipients {
		address, err := mail.ParseAddress(value)
		if err != nil || address.Address == "" || config.SMTPAllowedRecipientsRegexp != nil && !config.SMTPAllowedRecipientsRegexp.MatchString(address.Address) {
			return nil, errSMTPAPI
		}
		key := mailaddress.Key(address.Address)
		if seen[key] {
			return nil, errSMTPAPI
		}
		seen[key] = true
		result = append(result, address)
	}
	return result, nil
}

// smtpAPIFields applies the same strict header rules to routing and metadata.
func smtpAPIFields(headers mail.Header) (map[string]json.RawMessage, error) {
	values := textproto.MIMEHeader(headers).Values(mailevents.SMTPAPIHeader)
	if len(values) == 0 || len(values) == 1 && strings.TrimSpace(values[0]) == "" {
		return nil, nil
	}
	if len(values) != 1 {
		return nil, errSMTPAPI
	}
	raw, err := mailadapter.JSONHeaderObject(context.Background(), values[0])
	if err != nil {
		return nil, errSMTPAPI
	}
	fields := make(map[string]json.RawMessage, len(raw))
	for name, value := range raw {
		key := strings.ToLower(name)
		if _, exists := fields[key]; exists {
			return nil, errSMTPAPI
		}
		fields[key] = value
	}
	return fields, nil
}

func smtpAPIStringArguments(raw json.RawMessage) (map[string]string, error) {
	var input map[string]*string
	if json.Unmarshal(raw, &input) != nil || input == nil {
		return nil, errSMTPAPI
	}
	args := make(map[string]string, len(input))
	for name, value := range input {
		if value == nil {
			return nil, errSMTPAPI
		}
		args[name] = *value
	}
	return args, nil
}
