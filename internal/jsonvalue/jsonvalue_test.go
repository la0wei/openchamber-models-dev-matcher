package jsonvalue

import (
	"strings"
	"testing"
)

func mustString(t *testing.T, o *Object, key string) string {
	t.Helper()
	s, _ := StringField(o, key)
	return s
}

func TestRoundTripPreservesOrderUnicodeAndNumbers(t *testing.T) {
	obj, err := ParseObject([]byte(`{"文本":"值","n":1048576,"array":[true,null,{"x":"y"}]}`))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	formatted := Format(obj)
	if got := mustString(t, obj, "文本"); got != "值" {
		t.Fatalf("unicode round-trip = %q", got)
	}
	if got := IntField(obj, "n", 0); got != 1048576 {
		t.Fatalf("number = %d", got)
	}
	if !strings.Contains(formatted, `"n": 1048576`) {
		t.Fatalf("formatted missing number:\n%s", formatted)
	}
	// Key order preserved, multi-line, LF only.
	if obj.Keys[0] != "文本" || obj.Keys[1] != "n" {
		t.Fatalf("order lost: %v", obj.Keys)
	}
	if strings.ContainsRune(formatted, '\r') {
		t.Fatalf("formatted contains CR, want LF only:\n%s", formatted)
	}
	if !strings.ContainsRune(formatted, '\n') {
		t.Fatalf("formatted is not multi-line:\n%s", formatted)
	}
	reparsed, err := ParseObject([]byte(formatted))
	if err != nil {
		t.Fatalf("reparse: %v", err)
	}
	if mustString(t, reparsed, "文本") != "值" {
		t.Fatal("reparsed unicode mismatch")
	}
}

func TestRootMustBeObject(t *testing.T) {
	if _, err := ParseObject([]byte(`[1,2,3]`)); err == nil {
		t.Fatal("expected error for non-object root")
	}
}

func TestBOMStripped(t *testing.T) {
	obj, err := ParseObject([]byte("\xef\xbb\xbf{\"a\":1}"))
	if err != nil {
		t.Fatalf("parse BOM: %v", err)
	}
	if got := IntField(obj, "a", 0); got != 1 {
		t.Fatalf("a = %d", got)
	}
}
