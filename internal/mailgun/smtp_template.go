package mailgun

import (
	"context"
	"strings"

	"github.com/coreydaley/messagepit/internal/mailadapter"
	"github.com/coreydaley/messagepit/internal/storage"
)

// MIMETemplateBatch keeps one template revision for a personalized SMTP batch.
type MIMETemplateBatch struct {
	snapshot templateSnapshot
}

// RenderSMTP removes template-only headers and never treats replacement
// values as template source.
func (batch *MIMETemplateBatch) RenderSMTP(ctx context.Context, environmentID string, raw []byte, limit int, substitutions map[string]string, remaining *int) ([]byte, bool, error) {
	if remaining == nil || *remaining < 0 || len(substitutions) > mailadapter.MaxSubstitutions {
		return nil, false, ErrMIMETemplateInvalid
	}
	var model, prepare, finish func(string) (string, error)
	if len(substitutions) != 0 {
		for tag := range substitutions {
			if tag == "" {
				return nil, false, ErrMIMETemplateInvalid
			}
		}
		replacer := mailadapter.LiteralReplacer(substitutions)
		replace := func(source string, replacement *strings.Replacer, limit int) (string, error) {
			result, err := mailadapter.ReplaceLiteral(replacement, source, min(*remaining, limit))
			if err == nil {
				*remaining -= len(result)
			}
			return result, err
		}
		model = func(source string) (string, error) {
			result, err := replace(source, replacer, maxCustomHeaderBytes)
			if err == nil && result != source && !validHeader(result) {
				return "", ErrMIMETemplateInvalid
			}
			return result, err
		}
		markers := templateMarkers{remaining: remaining}
		var markerReplacer *strings.Replacer
		prepare = func(source string) (string, error) {
			if markerReplacer == nil {
				tags := make(map[string]string, len(substitutions))
				for tag, value := range substitutions {
					tags[tag] = markers.add(value)
				}
				markerReplacer = mailadapter.LiteralReplacer(tags)
			}
			return replace(source, markerReplacer, storage.MaxEmailBatchBytes)
		}
		finish = markers.finish
	}
	return renderMIMETemplate(ctx, environmentID, raw, limit, &batch.snapshot, model, prepare, finish)
}
