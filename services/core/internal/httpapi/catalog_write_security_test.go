package httpapi

import (
	"net/http/httptest"
	"strings"
	"testing"

	"tutor-platform/services/core/internal/domain"
)

func TestCatalogWriteGuardRequiredRevision(t *testing.T) {
	for _, body := range []string{`{}`, `{"expected_revision":null}`, `{"expected_revision":0}`, `{"expected_revision":-1}`, `{"expected_revision":2147483647}`, `{"expected_revision":"1"}`, `{"expected_revision":1.5}`, `{"expected_revision":1,"owner_id":"forged"}`} {
		request := httptest.NewRequest("POST", "/", strings.NewReader(body))
		var input catalogRevisionInput
		if err := decodeJSON(request, &input); err == nil && input.valid() {
			t.Errorf("unguarded/forged write accepted: %s", body)
		}
	}
	request := httptest.NewRequest("POST", "/", strings.NewReader(`{"expected_revision":1}`))
	var input catalogRevisionInput
	if err := decodeJSON(request, &input); err != nil || !input.valid() {
		t.Fatalf("valid revision rejected: %+v %v", input, err)
	}
	// Embedded request metadata must remain visible to the strict JSON decoder.
	request = httptest.NewRequest("PUT", "/", strings.NewReader(`{"expected_revision":3,"title":"Edited","topic_id":"topic"}`))
	var lesson struct {
		domain.LearningLessonInput
		catalogRevisionInput
	}
	if err := decodeJSON(request, &lesson); err != nil || !lesson.catalogRevisionInput.valid() || lesson.Title != "Edited" {
		t.Fatalf("embedded revision not decoded: %+v %v", lesson, err)
	}
}

func TestCatalogWriteGuardNonce(t *testing.T) {
	for _, test := range []struct {
		name    string
		headers []string
		body    string
		create  bool
		want    string
		valid   bool
	}{
		{"header", []string{"request-123"}, "", true, "request-123", true},
		{"body", nil, "request-123", true, "request-123", true},
		{"matching", []string{"request-123"}, "request-123", true, "request-123", true},
		{"missing", nil, "", true, "", false},
		{"different", []string{"request-123"}, "request-456", true, "", false},
		{"duplicate", []string{"request-123", "request-123"}, "", true, "", false},
		{"invalid", []string{"bad key"}, "", true, "", false},
		{"empty header", []string{""}, "request-123", true, "", false},
		{"put", nil, "", false, "", true},
		{"put nonce rejected", nil, "request-123", false, "", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/", nil)
			for _, value := range test.headers {
				r.Header.Add("Idempotency-Key", value)
			}
			got, err := catalogExerciseNonce(r, test.body, test.create)
			if (err == nil) != test.valid || got != test.want {
				t.Fatalf("nonce: got %q %v, want %q valid=%v", got, err, test.want, test.valid)
			}
		})
	}
}
