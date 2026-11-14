package smtpd

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"mime"
	"net/mail"

	"github.com/coreydaley/messagepit/internal/mailadapter"
	"github.com/coreydaley/messagepit/internal/mailevents"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/tools"
	"golang.org/x/net/http/httpguts"
)

// smtpAPIPersonalize never writes the private substitution map to the capture.
func smtpAPIPersonalize(ctx context.Context, base []byte, headers mail.Header, options smtpAPIOptions, index int, remaining *int, limit int) ([]byte, error) {
	body := base
	metadata := maps.Clone(options.metadata)
	if options.substitutions != nil {
		replaceWithin := func(source string, limit int) (string, error) {
			result, err := mailadapter.ReplaceLiteral(options.substitutions[index].replacer, source, min(*remaining, limit))
			if err != nil {
				return "", err
			}
			*remaining -= len(result)
			return result, nil
		}
		replace := func(source string) (string, error) { return replaceWithin(source, *remaining) }
		subjects := headers["Subject"]
		if len(subjects) > 1 {
			return nil, errSMTPAPI
		}
		if len(subjects) == 1 {
			original, err := mailadapter.DecodeMIMEHeader(subjects[0])
			if err != nil {
				return nil, errSMTPAPI
			}
			subject, err := replace(original)
			if err != nil {
				return nil, err
			}
			if !httpguts.ValidHeaderFieldValue(subject) {
				return nil, errSMTPAPI
			}
			if subject != original {
				encoded := mime.QEncoding.Encode("utf-8", subject)
				if len("Subject: ")+len(encoded) > 998 {
					return nil, errSMTPAPI
				}
				body, err = tools.SetMessageHeader(body, "Subject", encoded)
				if err != nil {
					return nil, errSMTPAPI
				}
			}
		}
		if options.uniqueArgs != nil {
			args := make(map[string]string, len(options.uniqueArgs))
			total := 0
			for name, original := range options.uniqueArgs {
				value, err := replaceWithin(original, maxSMTPAPIHeaderBytes)
				if err != nil {
					return nil, err
				}
				total += len(name) + len(value)
				if total > maxSMTPAPIHeaderBytes {
					return nil, storage.ErrEmailBatchTooLarge
				}
				args[name] = value
			}
			encoded, err := json.Marshal(args)
			if err != nil {
				return nil, errSMTPAPI
			}
			metadata["unique_args"] = encoded
		}
		var err error
		body, err = mailadapter.PersonalizeMIMEBody(ctx, body, limit, replace)
		if err != nil {
			if errors.Is(err, mailadapter.ErrPersonalizedMIME) {
				return nil, errSMTPAPI
			}
			return nil, err
		}
	}
	if len(metadata) != 0 {
		encoded, err := json.Marshal(metadata)
		if err != nil {
			return nil, errSMTPAPI
		}
		if options.substitutions != nil && len(encoded) > maxSMTPAPIHeaderBytes {
			return nil, storage.ErrEmailBatchTooLarge
		}
		body, err = tools.SetMessageHeader(body, mailevents.SMTPAPIHeader, string(encoded))
		if err != nil {
			return nil, errSMTPAPI
		}
	}
	return body, nil
}
