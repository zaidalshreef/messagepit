package mailadapter

import (
	"context"
	"mime"
	"reflect"
	"strings"
	"testing"
)

func TestVariableMetadata(t *testing.T) {
	want := map[string]string{
		"name": "مرحبا", "count": "9007199254740993", "active": "true", "nothing": "", "data": `{"nested":[1,"two"]}`,
	}
	headers := []string{
		`{"name":"مرحبا", "count":9007199254740993}`,
		`{"active":true, "nothing":null, "data":{"nested":[1, "two"]}}`,
	}
	got, err := VariableMetadata(context.Background(), headers)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("metadata mismatch: %v, %v", got, err)
	}
	encoded := mime.BEncoding.Encode("UTF-8", `{"name":"مرحبا"}`)
	got, err = VariableMetadata(context.Background(), []string{encoded})
	if err != nil || got["name"] != "مرحبا" {
		t.Fatal("encoded header was not decoded")
	}
}

func TestVariableMetadataRejectsAmbiguity(t *testing.T) {
	tests := [][]string{
		{`{"a":1,"a":2}`},
		{`{"a":1}`, `{"a":2}`},
		{`{"nested":{"x":1,"x":2}}`},
		{`{"a":"\ud800"}`},
		{`{"a":"\u0000"}`},
		{`{"":"value"}`},
		{`[]`}, {`null`}, {`{"a":`}, {string([]byte{0xff})},
		{`{"large":"` + strings.Repeat("x", 11<<10) + `"}`},
		{strings.Repeat(" ", maxVariableHeaderBytes+1)},
	}
	for _, input := range tests {
		if got, err := VariableMetadata(context.Background(), input); err == nil || got != nil {
			t.Fatalf("invalid metadata accepted: %#v", input)
		}
	}
}
