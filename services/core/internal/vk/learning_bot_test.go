package vk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSendNotificationUsesStableRandomID(t *testing.T) {
	forms := make(chan url.Values, 4)
	var count atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil || r.Method != http.MethodPost || r.URL.Path != "/method/messages.send" ||
			r.URL.RawQuery != "" || r.PostForm.Get("access_token") != "test-community-token" ||
			r.PostForm.Get("v") != "5.199" || r.PostForm.Get("peer_id") != "103" {
			t.Error("unexpected VK send request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		forms <- r.PostForm
		switch count.Add(1) {
		case 1:
			_, _ = io.WriteString(w, `{"error":{"error_code":6,"error_msg":"test-community-token"}}`)
		case 4:
			_, _ = io.WriteString(w, `{"error":{"error_code":901}}`)
		default:
			_, _ = io.WriteString(w, `{"response":421}`)
		}
	}))
	defer provider.Close()
	bot := NewLearningBotClient(17, "test-community-token", provider.URL, nil)
	const target = "https://repet.example/tasks/assignment"
	const id int64 = 99_123_456_789
	send := func(deliveryID int64) error {
		return bot.SendNotification(t.Context(), 103, deliveryID, "Появилось новое задание.", "Открыть задание", target)
	}

	var api *BotAPIError
	if err := send(id); !errors.As(err, &api) || api.Status != http.StatusTooManyRequests ||
		api.RetryAfter <= 0 || strings.Contains(err.Error(), "test-community-token") {
		t.Fatalf("unexpected throttle result %v", err)
	}
	for _, deliveryID := range []int64{id, id + 1} {
		if err := send(deliveryID); err != nil {
			t.Fatal(err)
		}
	}
	if err := send(id + 2); !errors.As(err, &api) || api.Status != http.StatusForbidden {
		t.Fatalf("unexpected result for blocked conversation %v", err)
	}
	first, second, other := <-forms, <-forms, <-forms
	randomID, err := strconv.ParseInt(first.Get("random_id"), 10, 32)
	if err != nil || randomID <= 0 || randomID%2 != 0 || first.Get("random_id") != second.Get("random_id") ||
		first.Get("random_id") == other.Get("random_id") {
		t.Fatalf("invalid delivery identifiers %q %q %q", first.Get("random_id"), second.Get("random_id"), other.Get("random_id"))
	}
	if keyboard := first.Get("keyboard"); !json.Valid([]byte(keyboard)) || !strings.Contains(keyboard, target) ||
		!strings.Contains(keyboard, "open_link") || first.Get("dont_parse_links") != "1" {
		t.Fatalf("unexpected keyboard %q", keyboard)
	}
}

func TestVKLongPollRedeemsPrivateReferralLinks(t *testing.T) {
	const (
		groupID = 17
		key     = "test-long-poll-key"
		secret  = "test-secret"
	)
	firstRef, secondRef := strings.Repeat("a", 43), strings.Repeat("b", 43)
	redeemed := make(chan LearningLinkRedemption, 8)
	var firstRefUses atomic.Int32
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != LearningLinkEndpoint || r.Header.Get("Authorization") != "Bearer "+secret {
			t.Error("invalid link redemption request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var input LearningLinkRedemption
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Error("invalid link redemption body")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		redeemed <- input
		if input.Code == firstRef && firstRefUses.Add(1) > 1 {
			_, _ = io.WriteString(w, `{"status":"linked"}`)
			return
		}
		_, _ = io.WriteString(w, `{"status":"reserved"}`)
	}))
	defer site.Close()

	message := func(event string, group, peer, sender, out int, body, ref, refSource string) map[string]any {
		return map[string]any{
			"type": "message_new", "group_id": group, "event_id": event,
			"object": map[string]any{"message": map[string]any{
				"peer_id": peer, "from_id": sender, "out": out, "text": body, "conversation_message_id": 10,
				"ref": ref, "ref_source": refSource,
			}},
		}
	}
	var sessions, polls atomic.Int32
	replies := make(chan url.Values, 8)
	acked := make(chan struct{}, 1)
	var provider *httptest.Server
	provider = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/method/groups.getLongPollServer":
			if err := r.ParseForm(); err != nil || r.PostForm.Get("group_id") != "17" || r.PostForm.Get("access_token") != "test-token" {
				t.Error("wrong Long Poll session request")
			}
			start := 21
			if sessions.Add(1) > 1 {
				start = 25
			}
			_, _ = fmt.Fprintf(w, `{"response":{"server":%q,"key":%q,"ts":"%d"}}`, provider.URL+"/poll", key, start)
		case "/poll":
			q := r.URL.Query()
			if r.Method != http.MethodGet || q.Get("key") != key || q.Get("act") != "a_check" ||
				q.Get("wait") != "25" || q.Get("access_token") != "" {
				t.Error("wrong Long Poll request")
			}
			switch polls.Add(1) {
			case 1:
				_, _ = io.WriteString(w, `{"failed":2}`)
			case 2:
				if q.Get("ts") != "21" {
					t.Error("cursor was lost after rotating the Long Poll key")
				}
				_, _ = io.WriteString(w, `{"failed":1,"ts":23}`)
			case 3:
				if q.Get("ts") != "23" {
					t.Error("cursor was not advanced after expired timestamp")
				}
				updates := []map[string]any{
					message("wrong-group", groupID+1, 101, 101, 0, "Начать", firstRef, "repet"),
					message("group-chat", groupID, 2_000_000_100, 101, 0, "", firstRef, "repet"),
					message("outbound", groupID, 101, 101, 1, "", firstRef, "repet"),
					message("foreign-source", groupID, 101, 101, 0, "", firstRef, "other"),
					message("plain-code", groupID, 101, 101, 0, firstRef, "", ""),
					message("prefixed-code", groupID, 102, 102, 0, "Код "+secondRef, "", ""),
					message("private-start", groupID, 101, 101, 0, "Начать", firstRef, "repet"),
					message("private-no-text", groupID, 102, 102, 0, "", secondRef, "repet"),
					message("private-replay", groupID, 101, 101, 0, "", firstRef, "repet"),
					message("malformed-ref", groupID, 103, 103, 0, "", "malformed", "repet"),
					message("private-help", groupID, 103, 103, 0, "Начать", "", ""),
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"ts": "24", "updates": updates})
			default:
				if q.Get("ts") != "24" {
					t.Error("processed updates were not acknowledged")
				}
				select {
				case acked <- struct{}{}:
				default:
				}
				_, _ = io.WriteString(w, `{"ts":"24","updates":[]}`)
			}
		case "/method/messages.send":
			if err := r.ParseForm(); err != nil {
				t.Error("invalid VK reply")
			}
			replies <- r.PostForm
			_, _ = io.WriteString(w, `{"response":99}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer provider.Close()

	bot, err := NewLearningBot(site.URL, "https://repet.example", secret, NewLearningBotClient(groupID, "test-token", provider.URL, nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		bot.Run(ctx, slog.New(slog.NewTextHandler(io.Discard, nil)))
	}()
	select {
	case <-acked:
	case <-ctx.Done():
		t.Fatal("VK Bot Long Poll did not process updates")
	}
	cancel()
	<-done

	wantRedemptions := []struct {
		ref string
		id  int64
	}{
		{firstRef, 101}, {secondRef, 102}, {firstRef, 101},
	}
	wantReplies := []struct {
		id   int64
		text string
	}{
		{101, "подтвердите"}, {102, "подтвердите"}, {101, "уже подключён"},
		{103, "Ссылка недействительна"}, {103, "Подключить уведомления"},
	}
	if len(redeemed) != len(wantRedemptions) || len(replies) != len(wantReplies) {
		t.Fatalf("unexpected number of redemptions %d and replies %d", len(redeemed), len(replies))
	}
	for _, want := range wantRedemptions {
		input := <-redeemed
		if input.Code != want.ref || input.UserID != want.id || input.ChatID != want.id || input.DisplayName != fmt.Sprintf("ВК ID %d", want.id) {
			t.Error("malformed redemption")
		}
	}
	for _, want := range wantReplies {
		reply := <-replies
		randomID, err := strconv.ParseInt(reply.Get("random_id"), 10, 32)
		if err != nil || randomID <= 0 || randomID%2 != 1 || reply.Get("peer_id") != strconv.FormatInt(want.id, 10) {
			t.Error("invalid VK command reply ID")
		}
		if !strings.Contains(reply.Get("message"), want.text) || strings.Contains(reply.Get("message"), "код") ||
			strings.Contains(reply.Encode(), firstRef) || strings.Contains(reply.Encode(), secondRef) ||
			!strings.Contains(reply.Get("keyboard"), "https://repet.example/settings?channel=vk#vk") {
			t.Error("reply differs from the referral workflow or discloses the token")
		}
	}
}

func TestVKRejectsRedirectsAndUntrustedPollServer(t *testing.T) {
	var requests atomic.Int32
	untrusted := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer untrusted.Close()
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/method/messages.send" {
			http.Redirect(w, r, untrusted.URL, http.StatusTemporaryRedirect)
			return
		}
		_, _ = fmt.Fprintf(w, `{"response":{"server":%q,"key":"secret-poll-key","ts":"12"}}`, untrusted.URL)
	}))
	defer provider.Close()
	bot := NewLearningBotClient(17, "test-token", provider.URL, nil)
	if _, err := bot.newPollSession(t.Context()); err == nil || strings.Contains(err.Error(), "secret-poll-key") {
		t.Fatalf("unexpected result for untrusted endpoint %v", err)
	}
	if err := bot.SendNotification(t.Context(), 1, 2, "test", "", ""); err == nil || requests.Load() != 0 {
		t.Fatal("a redirect carried a request outside the VK origin")
	}
}
