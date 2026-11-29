package telegram

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestPairingPollerRequiresCodeInPrivateChat(t *testing.T) {
	const code = "repet_testOnlyPairingCode0123456789"
	const updates = `{"ok":true,"result":[
		{"update_id":10,"message":{"text":"/start","chat":{"id":11,"type":"private"},"from":{"id":11}}},
		{"update_id":11,"message":{"text":"/start ` + code + `","chat":{"id":12,"type":"group"},"from":{"id":12}}},
		{"update_id":12,"message":{"text":"/start ` + code + `","chat":{"id":13,"type":"private"},"from":{"id":14}}},
		{"update_id":13,"message":{"text":"/start ` + code + `","chat":{"id":42,"type":"private"},"from":{"id":42}}}
	]}`
	calls := 0
	poller := NewPairingPoller("12345:synthetic-token", testTransport(func(request *http.Request) (*http.Response, error) {
		var requestBody struct {
			Offset int64 `json:"offset"`
		}
		if err := json.NewDecoder(request.Body).Decode(&requestBody); err != nil {
			t.Fatal(err)
		}
		if request.URL.Host != "api.telegram.org" || !strings.HasSuffix(request.URL.Path, "/getUpdates") {
			t.Fatal("unexpected pairing destination")
		}
		if want := []int64{0, 13}[calls]; requestBody.Offset != want {
			t.Fatalf("offset %d, want %d", requestBody.Offset, want)
		}
		calls++
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(updates))}, nil
	}))
	for range 2 {
		if chatID, err := poller.Poll(t.Context(), code); err != nil || chatID != 42 {
			t.Fatalf("pairing found chat %d, error %v", chatID, err)
		}
	}
}
