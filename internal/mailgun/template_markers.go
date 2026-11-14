package mailgun

import (
	"strconv"
	"strings"

	"github.com/coreydaley/messagepit/internal/mailadapter"
	"github.com/coreydaley/messagepit/internal/mailtemplate"
	"github.com/lithammer/shortuuid/v4"
)

// Values remain opaque while the template is parsed, then replace markers once.
type templateMarkers struct {
	prefix    string
	values    map[string]string
	remaining *int
}

func (markers *templateMarkers) add(value string) string {
	if markers.prefix == "" {
		markers.prefix = "__devlab_" + shortuuid.New() + "_"
		markers.values = make(map[string]string)
	}
	marker := markers.prefix + strconv.Itoa(len(markers.values)) + "__"
	markers.values[marker] = value
	return marker
}

func (markers *templateMarkers) finish(source string) (string, error) {
	if markers.prefix == "" || !strings.Contains(source, markers.prefix) {
		return source, nil
	}
	result, err := mailadapter.ReplaceLiteral(mailadapter.LiteralReplacer(markers.values), source, min(*markers.remaining, mailtemplate.MaxOutputBytes))
	if err == nil {
		*markers.remaining -= len(result)
	}
	return result, err
}
