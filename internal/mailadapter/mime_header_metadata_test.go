package mailadapter

import (
	"context"
	"encoding/base64"
	"fmt"
	"mime"
	"net/mail"
	"net/textproto"
	"reflect"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/internal/storage"
)

func parsedMetadataHeaders(t *testing.T, source string) mail.Header {
	t.Helper()
	message, err := mail.ReadMessage(strings.NewReader(source + "\r\n\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	return message.Header
}

func TestMIMEHeaderMetadata(t *testing.T) {
	encoded := mime.QEncoding.Encode("UTF-8", `{"greeting":"مرحبا"}`)
	headers := parsedMetadataHeaders(t,
		"x-sEs-mEsSaGe-TaGs: Campaign = spring_2026,\r\n\tstage = qa\r\n"+
			"X-SES-MESSAGE-TAGS: case=lower, Case=upper, empty=\r\n"+
			"x-MAILGUN-vARIABLES: "+encoded+"\r\n"+
			"X-Mailgun-Variables: {\"count\":42}\r\n"+
			"X-SES-MESSAGE-TAGS: =?UTF-8?Q?encoded=3Dlocal=5Fvalue?=")
	want := map[string]string{
		"Campaign": "spring_2026", "stage": "qa", "case": "lower", "Case": "upper", "empty": "",
		"greeting": "مرحبا", "count": "42", "encoded": "local_value",
	}
	got, err := MIMEHeaderMetadata(context.Background(), headers)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("combined metadata mismatch: got %#v, err %v", got, err)
	}
	got, err = MIMEHeaderMetadata(context.Background(), mail.Header{})
	if err != nil || !reflect.DeepEqual(got, map[string]string{}) {
		t.Fatalf("no-header result changed: got %#v, err %v", got, err)
	}
}

func TestMIMEHeaderMetadataRejectsInvalidTags(t *testing.T) {
	tests := []struct {
		name string
		tags []string
		vars []string
	}{
		{"empty field", []string{""}, nil},
		{"empty pair", []string{"first=ok,,next=ok"}, nil},
		{"trailing comma", []string{"first=ok,"}, nil},
		{"leading comma", []string{",first=ok"}, nil},
		{"missing equals", []string{"first"}, nil},
		{"missing name", []string{"=value"}, nil},
		{"multiple equals", []string{"first=a=b"}, nil},
		{"non ASCII name", []string{"مرحبا=value"}, nil},
		{"non ASCII value", []string{"first=مرحبا"}, nil},
		{"spaces in name", []string{"first name=value"}, nil},
		{"spaces in value", []string{"first=two words"}, nil},
		{"tab in value", []string{"first=two\twords"}, nil},
		{"punctuation in name", []string{"first.name=value"}, nil},
		{"punctuation in value", []string{"first=value!"}, nil},
		{"repeated same line", []string{"first=one,first=two"}, nil},
		{"repeated header", []string{"first=one", "first=two"}, nil},
		{"variable collision", []string{"first=two"}, []string{`{"first":"one"}`}},
		{"invalid variables", []string{"valid=value"}, []string{`{"duplicate":1,"duplicate":2}`}},
		{"unsupported charset", []string{"=?x-invalid-charset?Q?first=3Done?="}, nil},
		{"decoded non ASCII", []string{"=?UTF-8?B?Zmlyc3Q92YXYsdit2KjYpw==?="}, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			headers := mail.Header{
				textproto.CanonicalMIMEHeaderKey("X-SES-MESSAGE-TAGS"):  tc.tags,
				textproto.CanonicalMIMEHeaderKey("X-Mailgun-Variables"): tc.vars,
			}
			got, err := MIMEHeaderMetadata(context.Background(), headers)
			if err == nil || got != nil {
				t.Fatalf("invalid headers accepted: got %#v, err %v", got, err)
			}
			if strings.Contains(err.Error(), "first") || strings.Contains(err.Error(), "مرحبا") {
				t.Fatal("error exposed metadata")
			}
		})
	}
}

func encodedUTF16BEWord(content string) string {
	var utf16 []byte
	for _, char := range content {
		utf16 = append(utf16, byte(char>>8), byte(char))
	}
	return "=?UTF-16BE?B?" + base64.StdEncoding.EncodeToString(utf16) + "?="
}

func TestMIMEHeaderMetadataDecodedAggregateBound(t *testing.T) {
	// UTF-16BE encoded words can decode to more UTF-8 bytes than their source.
	content := `{"v":"` + strings.Repeat("ࠀ", 3000) + `"}`
	encoded := encodedUTF16BEWord(content)
	decoded, err := DecodeMIMEHeader(encoded)
	if err != nil || decoded != content {
		t.Fatal("invalid encoded-word test fixture")
	}
	tag := "key=value" + strings.Repeat(" ", MaxJSONHeaderBytes-len(encoded)-len("key=value"))
	if len(decoded)+len(tag) <= MaxJSONHeaderBytes || !storage.ValidCaptureMetadata(map[string]string{"v": strings.Repeat("ࠀ", 3000), "key": "value"}) {
		t.Fatal("decoded-boundary test fixture does not isolate the header limit")
	}
	headers := mail.Header{
		textproto.CanonicalMIMEHeaderKey("X-Mailgun-Variables"): {encoded},
		textproto.CanonicalMIMEHeaderKey("X-SES-MESSAGE-TAGS"):  {tag},
	}
	if got, err := MIMEHeaderMetadata(context.Background(), headers); err == nil || got != nil {
		t.Fatal("decoded aggregate above 32 KiB was accepted")
	}
}

func TestMIMEHeaderMetadataPreservesVariableOnlyHeaders(t *testing.T) {
	content := `{"v":"` + strings.Repeat("ࠀ", 3000) + `"}`
	encoded := encodedUTF16BEWord(content)
	decoded, err := DecodeMIMEHeader(encoded)
	if err != nil || decoded != content {
		t.Fatal("invalid encoded-word test fixture")
	}
	second := "{}" + strings.Repeat(" ", MaxJSONHeaderBytes-len(encoded)-2)
	if len(decoded)+len(second) <= MaxJSONHeaderBytes {
		t.Fatal("test fixture did not exceed the decoded aggregate limit")
	}
	variables := []string{encoded, second}
	want, err := VariableMetadata(context.Background(), variables)
	if err != nil || want["v"] != strings.Repeat("ࠀ", 3000) {
		t.Fatal("previous variable-only behavior rejected the test fixture")
	}
	headers := mail.Header{textproto.CanonicalMIMEHeaderKey("X-Mailgun-Variables"): variables}
	got, err := MIMEHeaderMetadata(context.Background(), headers)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal("variable-only headers changed behavior")
	}
}

func TestMIMEHeaderMetadataBounds(t *testing.T) {
	ses := textproto.CanonicalMIMEHeaderKey("X-SES-MESSAGE-TAGS")
	variables := textproto.CanonicalMIMEHeaderKey("X-Mailgun-Variables")
	name, value := strings.Repeat("n", 256), strings.Repeat("v", 256)
	got, err := MIMEHeaderMetadata(context.Background(), mail.Header{ses: {name + "=" + value}})
	if err != nil || got[name] != value {
		t.Fatal("256-byte name or value rejected")
	}
	for _, tag := range []string{name + "n=value", "name=" + value + "v"} {
		if got, err := MIMEHeaderMetadata(context.Background(), mail.Header{ses: {tag}}); err == nil || got != nil {
			t.Fatal("oversized tag accepted")
		}
	}
	variable := `{"source":"local"}`
	tag := "key=value"
	atLimit := tag + strings.Repeat(" ", MaxJSONHeaderBytes-len(variable)-len(tag))
	got, err = MIMEHeaderMetadata(context.Background(), mail.Header{variables: {variable}, ses: {atLimit}})
	if err != nil || got["source"] != "local" || got["key"] != "value" {
		t.Fatal("aggregate header limit boundary rejected")
	}
	if got, err := MIMEHeaderMetadata(context.Background(), mail.Header{variables: {variable}, ses: {atLimit + " "}}); err == nil || got != nil {
		t.Fatal("aggregate header bytes exceeded the bound")
	}
	var pairs []string
	for i := 0; i < 20; i++ {
		pairs = append(pairs, fmt.Sprintf("%03d", i)+strings.Repeat("k", 253)+"="+value)
	}
	if got, err := MIMEHeaderMetadata(context.Background(), mail.Header{ses: {strings.Join(pairs, ",")}}); err == nil || got != nil {
		t.Fatal("metadata exceeding the shared 10 KiB limit was accepted")
	}
}
