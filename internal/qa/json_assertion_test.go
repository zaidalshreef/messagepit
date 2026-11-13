package qa

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

func TestJSONAssertion(t *testing.T) {
	tests := []struct {
		name, body, pointer, expected, result string
	}{
		{"root", `{"a":1,"b":[true,null]}`, "", `{"b":[true,null],"a":1.0}`, "match"},
		{"nested", `{"events":[{"status":"sent"}]}`, "/events/0/status", `"sent"`, "match"},
		{"escape", `{"a/b":{"~key":"ok","~1":"tilde"}}`, "/a~1b/~0key", `"ok"`, "match"},
		{"escape order", `{"~1":"tilde"}`, "/~01", `"tilde"`, "match"},
		{"unicode", `{"الحدث":"نجاح"}`, "/الحدث", `"\u0646\u062c\u0627\u062d"`, "match"},
		{"null is present", `{"value":null}`, "/value", `null`, "match"},
		{"missing is not null", `{}`, "/value", `null`, "missing"},
		{"different type", `{"value":"1"}`, "/value", `1`, "mismatch"},
		{"large integers differ", `{"value":9007199254740993}`, "/value", `9007199254740992`, "mismatch"},
		{"decimal equivalence", `{"value":1200.00}`, "/value", `12e2`, "match"},
		{"negative zero", `{"value":-0e10}`, "/value", `0`, "match"},
		{"large exponent", `1e1000000`, "", `10e999999`, "match"},
		{"valid surrogate pair", `"\ud83d\ude00"`, "", `"😀"`, "match"},
		{"literal surrogate text", `"\\ud800"`, "", `"\\ud800"`, "match"},
		{"object numeric key", `{"01":"yes"}`, "/01", `"yes"`, "match"},
		{"array leading zero", `["yes"]`, "/00", `"yes"`, "missing"},
		{"array dash", `["yes"]`, "/-", `"yes"`, "missing"},
		{"array out of range", `[1]`, "/100000000000000000000000000000000", `1`, "missing"},
		{"no unicode normalization", `{"é":1}`, "/e\u0301", `1`, "missing"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := CheckJSON(context.Background(), []byte(tc.body), tc.pointer, []byte(tc.expected))
			if err != nil || got != tc.result {
				t.Fatalf("result %q, error %v; want %q", got, err, tc.result)
			}
		})
	}
}

func TestJSONAssertionNumberEquivalence(t *testing.T) {
	random := rand.New(rand.NewSource(42))
	for range 1000 {
		number := random.Int63n(2_000_000_000) - 1_000_000_000
		decimal := fmt.Sprintf("%d", number)
		equivalent := fmt.Sprintf("%d00e-2", number)
		if number == 0 {
			equivalent = "0.00"
		}
		got, err := CheckJSON(context.Background(), []byte(decimal), "", []byte(equivalent))
		if err != nil || got != "match" {
			t.Fatalf("equivalent values %s and %s: %q, %v", decimal, equivalent, got, err)
		}
		got, err = CheckJSON(context.Background(), []byte(decimal), "", []byte(fmt.Sprintf("%d", number+1)))
		if err != nil || got != "mismatch" {
			t.Fatalf("different values near %s: %q, %v", decimal, got, err)
		}
	}
}

func TestJSONAssertionRejectsAmbiguousAndUnboundedInput(t *testing.T) {
	tests := []struct {
		name, body, pointer, expected string
		want                          error
	}{
		{"pointer prefix", `{}`, "value", `1`, ErrInvalidJSONPointer},
		{"pointer escape", `{}`, "/x~2y", `1`, ErrInvalidJSONPointer},
		{"pointer length", `{}`, "/" + strings.Repeat("x", 512), `1`, ErrInvalidJSONPointer},
		{"expected malformed", `{}`, "", `1 2`, ErrInvalidJSONExpected},
		{"expected duplicates", `{}`, "", `{"a":1,"a":2}`, ErrInvalidJSONExpected},
		{"expected surrogate", `{}`, "", `"\ud800"`, ErrInvalidJSONExpected},
		{"expected too large", `{}`, "", `"` + strings.Repeat("x", 8192) + `"`, ErrInvalidJSONExpected},
		{"body duplicate", `{"a":1,"a":2}`, "/a", `2`, ErrInvalidJSONDocument},
		{"escaped duplicate", `{"a":1,"\u0061":2}`, "/a", `2`, ErrInvalidJSONDocument},
		{"nested duplicate", `{"a":{"x":1,"x":2},"ok":true}`, "/ok", `true`, ErrInvalidJSONDocument},
		{"body malformed", `{"a":1} {}`, "/a", `1`, ErrInvalidJSONDocument},
		{"body invalid utf8", string([]byte{'"', 0xff, '"'}), "", `"x"`, ErrInvalidJSONDocument},
		{"body surrogate", `"\udc00"`, "", `"x"`, ErrInvalidJSONDocument},
		{"body depth", strings.Repeat("[", 66) + `0` + strings.Repeat("]", 66), "", `0`, ErrInvalidJSONDocument},
		{"body node count", `[` + strings.Repeat(`0,`, 100000) + `0]`, "", `0`, ErrInvalidJSONDocument},
		{"body too large", `"` + strings.Repeat("x", 1<<20) + `"`, "", `"x"`, ErrInvalidJSONDocument},
		{"number too long", strings.Repeat("9", 129), "", `1`, ErrInvalidJSONDocument},
		{"number exponent", `1e1000001`, "", `1`, ErrInvalidJSONDocument},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := CheckJSON(context.Background(), []byte(tc.body), tc.pointer, []byte(tc.expected))
			if !errors.Is(err, tc.want) {
				t.Fatalf("error %v; want %v", err, tc.want)
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := CheckJSON(ctx, []byte(`{}`), "", []byte(`{}`)); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled check: %v", err)
	}
}

func TestJSONAssertionRequestValidation(t *testing.T) {
	valid := []byte(`{"pointer":"/status","expected_json":"\"sent\""}`)
	pointer, expected, err := ParseJSONAssertionRequest(context.Background(), valid)
	if err != nil || pointer != "/status" || string(expected) != `"sent"` {
		t.Fatalf("valid request: pointer=%q expected=%q err=%v", pointer, expected, err)
	}
	for _, invalid := range []string{
		`{}`, `{"pointer":null,"expected_json":"null"}`, `{"pointer":""}`,
		`{"pointer":"","expected_json":"null","extra":1}`,
		`{"pointer":"","pointer":"/x","expected_json":"null"}`,
		`{"pointer":"\ud800","expected_json":"null"}`,
		`{"pointer":"","expected_json":"null"}{}`,
	} {
		if _, _, err := ParseJSONAssertionRequest(context.Background(), []byte(invalid)); !errors.Is(err, ErrInvalidJSONRequest) {
			t.Fatalf("invalid request accepted: %v", err)
		}
	}
}
