// Package tools provides various methods for various things
package tools

import (
	"bytes"
	"errors"
	"net/mail"
	"strings"

	"github.com/coreydaley/messagepit/internal/logger"
)

// visitMessageHeaders visits complete fields, including continuation lines,
// without normalizing bytes or scanning the body. Callers validate the message.
func visitMessageHeaders(msg []byte, visit func(name []byte, start, end int) bool) error {
	start := -1
	var name []byte
	for pos := 0; pos < len(msg); {
		end := bytes.IndexByte(msg[pos:], '\n')
		if end < 0 {
			end = len(msg)
		} else {
			end += pos + 1
		}
		line := bytes.TrimSuffix(msg[pos:end], []byte("\n"))
		line = bytes.TrimSuffix(line, []byte("\r"))
		if len(line) == 0 {
			if start >= 0 {
				visit(name, start, pos)
			}
			return nil
		}
		if line[0] != ' ' && line[0] != '\t' {
			if start >= 0 && !visit(name, start, pos) {
				return nil
			}
			colon := bytes.IndexByte(line, ':')
			if colon < 0 {
				return errors.New("invalid message header")
			}
			start, name = pos, line[:colon]
		} else if start < 0 {
			return errors.New("invalid message header continuation")
		}
		pos = end
	}
	if start >= 0 {
		visit(name, start, len(msg))
	}
	return nil
}

// RewriteMessageHeaders replaces complete header fields while preserving the
// untouched fields and body. A nil replacement removes the field.
func RewriteMessageHeaders(msg []byte, rewrite func(name string, field []byte) ([]byte, error)) ([]byte, error) {
	if _, err := mail.ReadMessage(bytes.NewReader(msg)); err != nil {
		return nil, err
	}
	var output []byte
	cursor := 0
	var rewriteErr error
	err := visitMessageHeaders(msg, func(name []byte, start, end int) bool {
		var replacement []byte
		replacement, rewriteErr = rewrite(string(name), msg[start:end])
		if rewriteErr != nil {
			return false
		}
		output = append(output, msg[cursor:start]...)
		output = append(output, replacement...)
		cursor = end
		return true
	})
	if err != nil {
		return nil, err
	}
	if rewriteErr != nil {
		return nil, rewriteErr
	}
	return append(output, msg[cursor:]...), nil
}

// RemoveMessageHeaders removes every instance of each named header.
func RemoveMessageHeaders(msg []byte, headers []string) ([]byte, error) {
	if _, err := mail.ReadMessage(bytes.NewReader(msg)); err != nil {
		return nil, err
	}
	var output []byte
	cursor := 0
	err := visitMessageHeaders(msg, func(name []byte, start, end int) bool {
		for _, header := range headers {
			if strings.EqualFold(string(name), header) {
				output = append(output, msg[cursor:start]...)
				cursor = end
				break
			}
		}
		return true
	})
	if err != nil {
		return nil, err
	}
	if cursor == 0 {
		return msg, nil
	}
	output = append(output, msg[cursor:]...)
	if len(output) == 0 {
		return []byte("\r\n"), nil
	}
	return output, nil
}

// SetMessageHeader updates the first instance of a header or prepends it if absent.
func SetMessageHeader(msg []byte, header, value string) ([]byte, error) {
	if _, err := mail.ReadMessage(bytes.NewReader(msg)); err != nil {
		return nil, err
	}
	start, end := -1, -1
	err := visitMessageHeaders(msg, func(name []byte, from, to int) bool {
		if strings.EqualFold(string(name), header) {
			start, end = from, to
			return false
		}
		return true
	})
	if err != nil {
		return nil, err
	}
	if start >= 0 {
		ending := ""
		firstNewline := bytes.IndexByte(msg[start:end], '\n')
		if firstNewline >= 0 {
			ending = "\n"
			if firstNewline > 0 && msg[start+firstNewline-1] == '\r' {
				ending = "\r\n"
			}
		}
		result := make([]byte, 0, len(msg)+len(value))
		result = append(result, msg[:start]...)
		result = append(result, []byte(header+": "+value+ending)...)
		return append(result, msg[end:]...), nil
	}
	return append([]byte(header+": "+value+"\r\n"), msg...), nil
}

// OverrideFromHeader replaces the From address and preserves its original value.
func OverrideFromHeader(msg []byte, address string) ([]byte, error) {
	m, err := mail.ReadMessage(bytes.NewReader(msg))
	if err != nil {
		return nil, err
	}
	originalFrom := m.Header.Get("From")
	replacement := address
	if originalFrom != "" {
		if from, err := mail.ParseAddress(originalFrom); err == nil {
			originalFrom = from.Address
			from.Address = address
			replacement = from.String()
		}
	}
	msg, err = SetMessageHeader(msg, "From", replacement)
	if err != nil {
		return nil, err
	}
	if originalFrom != "" {
		msg = append([]byte("X-Original-From: "+originalFrom+"\r\n"), msg...)
		logger.Log().Debugf("[relay] Replaced From email address with %s", address)
	} else {
		logger.Log().Debugf("[relay] Added From email: %s", address)
	}
	return msg, nil
}
