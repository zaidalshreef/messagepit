package mimeparser

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jhillyerd/enmime/v2"
)

const expectedMIMEPartLimit = 1000

func multipartFixture(parts int, contentType bool) string {
	var body strings.Builder
	body.WriteString("From: sender@example.test\r\nSubject: synthetic multipart\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=outer\r\n\r\n")
	for i := 0; i < parts; i++ {
		body.WriteString("--outer\r\n")
		if contentType {
			body.WriteString("Content-Type: text/plain\r\n")
		}
		body.WriteString("\r\nsynthetic\r\n")
	}
	body.WriteString("--outer--\r\n")
	return body.String()
}

func nestedMultipartFixture() string {
	var body strings.Builder
	body.WriteString("From: sender@example.test\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=outer\r\n\r\n")
	for group := 0; group < 2; group++ {
		boundary := fmt.Sprintf("inner%d", group)
		fmt.Fprintf(&body, "--outer\r\nContent-Type: multipart/mixed; boundary=%s\r\n\r\n", boundary)
		for i := 0; i < 500; i++ {
			fmt.Fprintf(&body, "--%s\r\nContent-Type: text/plain\r\n\r\nsynthetic\r\n", boundary)
		}
		fmt.Fprintf(&body, "--%s--\r\n", boundary)
	}
	body.WriteString("--outer--\r\n")
	return body.String()
}

func TestParserBoundsMIMEParts(t *testing.T) {
	parser := New()
	for _, tc := range []struct {
		name    string
		message string
		wantErr bool
	}{
		{"at limit", multipartFixture(expectedMIMEPartLimit, true), false},
		{"above limit", multipartFixture(expectedMIMEPartLimit+1, true), true},
		{"missing content types", multipartFixture(expectedMIMEPartLimit+1, false), true},
		{"nested parts", nestedMultipartFixture(), true},
		{"reuse after rejection", multipartFixture(2, true), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			envelope, err := parser.ReadEnvelope(strings.NewReader(tc.message))
			if tc.wantErr {
				var limit *enmime.TooManyPartsError
				if !errors.As(err, &limit) || limit.Limit != expectedMIMEPartLimit || envelope != nil {
					t.Fatalf("message exceeding the MIME part limit returned %v", err)
				}
				return
			}
			if err != nil || envelope == nil {
				t.Fatalf("message within the MIME part limit was rejected: %v", err)
			}
		})
	}
}

func TestParserBoundsDeepMultipart(t *testing.T) {
	var message strings.Builder
	message.WriteString("From: sender@example.test\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=B0\r\n\r\n")
	for i := 0; i < expectedMIMEPartLimit+1; i++ {
		fmt.Fprintf(&message, "--B%d\r\nContent-Type: multipart/mixed; boundary=B%d\r\n\r\n", i, i+1)
	}
	message.WriteString("--B1001\r\nContent-Type: text/plain\r\n\r\nsynthetic\r\n")
	for i := expectedMIMEPartLimit + 1; i >= 0; i-- {
		fmt.Fprintf(&message, "--B%d--\r\n", i)
	}
	envelope, err := New().ReadEnvelope(strings.NewReader(message.String()))
	var limit *enmime.TooManyPartsError
	if !errors.As(err, &limit) || limit.Limit != expectedMIMEPartLimit || envelope != nil {
		t.Fatalf("deeply nested message returned %v", err)
	}
}
