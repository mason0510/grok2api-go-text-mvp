package httpserver

import "testing"

func TestRejectMediaPayload(t *testing.T) {
	if err := rejectMediaPayload([]byte(`{"model":"grok-4.1-fast","messages":[{"role":"user","content":"hi"}]}`)); err != nil {
		t.Fatalf("text payload should pass: %v", err)
	}
	if err := rejectMediaPayload([]byte(`{"model":"grok-imagine-1.0","prompt":"hi"}`)); err == nil {
		t.Fatalf("media payload should be rejected")
	}
}
