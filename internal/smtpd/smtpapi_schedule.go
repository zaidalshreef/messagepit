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
	"github.com/coreydaley/messagepit/internal/mailevents"
	"github.com/coreydaley/messagepit/internal/qa"
	"github.com/coreydaley/messagepit/internal/storage"
)

var errSMTPAPI = errors.New("invalid SMTP API header")

type smtpAPIOptions struct {
	scheduled  bool
	globalDue  time.Time
	expanded   bool
	recipients []*mail.Address
	due        []time.Time
	metadata   string
}

// parseSMTPAPI keeps category-only headers on their existing capture path.
func parseSMTPAPI(headers mail.Header, envelope []string, now time.Time) (smtpAPIOptions, error) {
	var options smtpAPIOptions
	values := textproto.MIMEHeader(headers).Values(mailevents.SMTPAPIHeader)
	if len(values) == 0 || len(values) == 1 && strings.TrimSpace(values[0]) == "" {
		return options, nil
	}
	if len(values) != 1 || qa.ValidateStrictJSON(context.Background(), []byte(values[0]), 32<<10) != nil {
		return options, errSMTPAPI
	}
	var raw map[string]json.RawMessage
	if json.Unmarshal([]byte(values[0]), &raw) != nil || raw == nil {
		return options, errSMTPAPI
	}
	fields := make(map[string]json.RawMessage, len(raw))
	for name, value := range raw {
		key := strings.ToLower(name)
		if _, exists := fields[key]; exists {
			return options, errSMTPAPI
		}
		fields[key] = value
	}
	if len(fields["batch_id"]) != 0 {
		return options, errSMTPAPI
	}
	global, hasGlobal, err := mailadapter.ParseUnixSchedule(fields["send_at"], now)
	if err != nil {
		return options, errSMTPAPI
	}
	each, hasEach := fields["send_each_at"]
	_, hasTo := fields["to"]
	if hasGlobal && hasEach {
		return options, errSMTPAPI
	}
	options.scheduled, options.globalDue, options.expanded = hasGlobal || hasEach, global, hasTo || hasEach
	if !options.scheduled && !options.expanded {
		return options, nil
	}
	// These fields affect routing or message transformation and cannot be
	// silently passed through as if the simulator applied them.
	for name := range fields {
		switch name {
		case "to", "send_at", "send_each_at", "category", "unique_args":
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
	limit := config.SMTPMaxRecipients
	if limit == 0 {
		limit = 100
	}
	if limit > storage.MaxEmailBatchMessages {
		limit = storage.MaxEmailBatchMessages
	}
	if len(recipients) == 0 || len(recipients) > limit {
		return options, errSMTPAPI
	}
	seen := make(map[string]bool, len(recipients))
	for _, value := range recipients {
		address, err := mail.ParseAddress(value)
		if err != nil || address.Address == "" || config.SMTPAllowedRecipientsRegexp != nil && !config.SMTPAllowedRecipientsRegexp.MatchString(address.Address) {
			return options, errSMTPAPI
		}
		key := strings.ToLower(address.Address)
		if seen[key] {
			return options, errSMTPAPI
		}
		seen[key] = true
		options.recipients = append(options.recipients, address)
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
	retained := make(map[string]json.RawMessage, 2)
	for _, name := range []string{"category", "unique_args"} {
		if value, ok := fields[name]; ok {
			retained[name] = value
		}
	}
	if len(retained) != 0 {
		encoded, err := json.Marshal(retained)
		if err != nil {
			return smtpAPIOptions{}, errSMTPAPI
		}
		options.metadata = string(encoded)
	}
	return options, nil
}
