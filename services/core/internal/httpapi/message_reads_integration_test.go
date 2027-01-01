package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/application"
	"tutor-platform/services/core/internal/auth"
	"tutor-platform/services/core/internal/config"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
	"tutor-platform/services/core/internal/store"
)

func TestMessageReadsPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	pool, err := pgxpool.New(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err = store.Migrate(t.Context(), pool, filepath.Join("..", "..", "migrations")); err != nil {
		t.Fatal(err)
	}
	st := store.New(pool)
	id := func() string {
		v, e := platform.NewUUID()
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	register := func(role domain.Role) (domain.User, string) {
		u, token, e := st.RegisterUser(t.Context(), id()+"@example.test", "Message fixture", "Password123!", role, "test", "127.0.0.1")
		if e != nil {
			t.Fatal(e)
		}
		return u, token
	}
	tutor, tutorSession := register(domain.RoleTutor)
	student, studentSession := register(domain.RoleStudent)
	peer, peerSession := register(domain.RoleStudent)
	admin, err := st.EnsureUser(t.Context(), auth.Principal{UserID: id(), Email: id() + "@example.test", DisplayName: "Admin test fixture", Role: domain.RoleAdmin})
	if err != nil {
		t.Fatal(err)
	}
	adminSession, err := st.CreateSession(t.Context(), admin, "test", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	_, inv, err := st.CreateInvitation(t.Context(), tutor, student.Email, "")
	if err != nil {
		t.Fatal(err)
	}
	relation, err := st.AcceptInvitation(t.Context(), student, inv)
	if err != nil {
		t.Fatal(err)
	}
	conversations, err := st.ListConversations(t.Context(), student)
	if err != nil || len(conversations) != 1 {
		t.Fatal(err, conversations)
	}
	conv := conversations[0].ID
	srv := httptest.NewServer(NewServer(config.Config{RequestBodyLimitByte: 1 << 20}, slog.New(slog.NewTextHandler(io.Discard, nil)), st, auth.DevProvider{}))
	defer srv.Close()
	call := func(token, method, path string, body any, key string, want int, out any) {
		t.Helper()
		data, e := json.Marshal(body)
		if e != nil {
			t.Fatal(e)
		}
		req, e := http.NewRequest(method, srv.URL+path, bytes.NewReader(data))
		if e != nil {
			t.Fatal(e)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
		req.AddCookie(&http.Cookie{Name: store.SessionCookieName, Value: token})
		res, e := srv.Client().Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		raw, e := io.ReadAll(res.Body)
		if e != nil {
			t.Fatal(e)
		}
		if res.StatusCode != want {
			t.Fatalf("%s %s=%d want%d %s", method, path, res.StatusCode, want, raw)
		}
		if out != nil {
			if e = json.Unmarshal(raw, out); e != nil {
				t.Fatal(e)
			}
		}
	}
	const rosterPath = "/api/v1/dashboard?include=relations,conversations,notification_summary&roster_version="
	loadRoster := func(version string) dashboardResponse {
		t.Helper()
		var response dashboardResponse
		call(tutorSession, "GET", rosterPath+version, nil, "", 200, &response)
		if response.User.ID != tutor.ID || len(response.RosterVersion) != 32 || response.NotificationSummary == nil || response.Notifications != nil {
			t.Fatalf("unexpected roster response: %+v", response)
		}
		return response
	}
	roster := loadRoster("")
	if roster.Relations == nil || len(*roster.Relations) != 1 || roster.Conversations == nil || len(*roster.Conversations) != 1 {
		t.Fatalf("initial roster is incomplete: %+v", roster)
	}
	unchanged := loadRoster(roster.RosterVersion)
	if unchanged.Relations != nil || unchanged.Conversations != nil || unchanged.RosterVersion != roster.RosterVersion {
		t.Fatalf("unchanged roster included its arrays: %+v", unchanged)
	}
	call(studentSession, "GET", rosterPath, nil, "", 403, nil)
	call(tutorSession, "GET", "/api/v1/dashboard?include=relations&roster_version=", nil, "", 400, nil)
	path := "/api/v1/messages/conversations/" + conv
	pollPath := "/api/v1/messages/conversations?conversation_id=" + conv + "&list_version="
	pollChat := func(session, version, cursor string) domain.ChatUpdates {
		t.Helper()
		var response domain.ChatUpdates
		call(session, "GET", pollPath+version+cursor, nil, "", 200, &response)
		if len(response.ListVersion) != 32 || len(response.NotificationSummary.Version) != 32 {
			t.Fatalf("missing versions: %+v", response)
		}
		return response
	}
	initialChat := pollChat(studentSession, "", "")
	if initialChat.Conversations == nil || len(*initialChat.Conversations) != 1 || initialChat.Thread == nil || len(initialChat.Thread.Messages) != 0 {
		t.Fatalf("unexpected initial chat: %+v", initialChat)
	}
	var chatDashboard dashboardResponse
	call(studentSession, "GET", "/api/v1/dashboard?include=conversations,notification_summary,conversation_list_version", nil, "", 200, &chatDashboard)
	if chatDashboard.ConversationListVersion != initialChat.ListVersion || chatDashboard.Conversations == nil || chatDashboard.NotificationSummary == nil {
		t.Fatalf("initial chat dashboard has no matching snapshot: %+v", chatDashboard)
	}
	call(studentSession, "GET", pollPath+"&after_sequence=-1", nil, "", 400, nil)
	nonce := id()
	var first, again, second domain.Message
	call(tutorSession, "POST", path, map[string]string{"body": "Hello"}, nonce, 201, &first)
	call(tutorSession, "POST", path, map[string]string{"body": "Hello"}, nonce, 201, &again)
	if again.ID != first.ID || again.Sequence != first.Sequence || first.Sequence < 1 {
		t.Fatal("message replay/order", first, again)
	}
	call(tutorSession, "POST", path, map[string]string{"body": "Changed"}, nonce, 409, nil)
	call(tutorSession, "POST", path, map[string]string{"body": "Second · Повторим дроби · Ёжик"}, id(), 201, &second)
	if second.Sequence <= first.Sequence {
		t.Fatal("non-monotone order")
	}
	afterMessage := loadRoster(roster.RosterVersion)
	if afterMessage.RosterVersion == roster.RosterVersion || afterMessage.Conversations == nil ||
		len(*afterMessage.Conversations) != 1 || (*afterMessage.Conversations)[0].LastMessage != second.Body {
		t.Fatalf("new message did not refresh the roster: %+v", afterMessage)
	}
	roster = afterMessage
	var updates domain.ConversationMessages
	after := "?after_sequence=" + strconv.FormatInt(first.Sequence, 10)
	call(studentSession, "GET", path+after, nil, "", 200, &updates)
	if len(updates.Messages) != 1 || updates.Messages[0].ID != second.ID {
		t.Fatal("incremental history did not start after the cursor", updates)
	}
	chat := pollChat(studentSession, initialChat.ListVersion, "&after_sequence="+strconv.FormatInt(first.Sequence, 10))
	if chat.ListVersion == initialChat.ListVersion || chat.Conversations == nil || (*chat.Conversations)[0].UnreadCount != 2 ||
		chat.Thread == nil || len(chat.Thread.Messages) != 1 || chat.Thread.Messages[0].ID != second.ID {
		t.Fatalf("missing chat changes: %+v", chat)
	}
	idleChat := pollChat(studentSession, chat.ListVersion, "&after_sequence="+strconv.FormatInt(second.Sequence, 10))
	if idleChat.ListVersion != chat.ListVersion || idleChat.Conversations != nil || idleChat.Thread == nil || len(idleChat.Thread.Messages) != 0 {
		t.Fatalf("unchanged chat included old data: %+v", idleChat)
	}
	foreignChat := pollChat(peerSession, "", "")
	if foreignChat.Thread != nil || foreignChat.Conversations == nil || len(*foreignChat.Conversations) != 0 {
		t.Fatalf("foreign chat leaked data: %+v", foreignChat)
	}
	call(studentSession, "GET", path+"?before_sequence="+strconv.FormatInt(second.Sequence, 10), nil, "", 200, &updates)
	if len(updates.Messages) != 1 || updates.Messages[0].ID != first.ID {
		t.Fatal("older history included the cursor or a later message", updates)
	}
	call(studentSession, "GET", path+"?after_sequence="+strconv.FormatInt(second.Sequence, 10), nil, "", 200, &updates)
	if len(updates.Messages) != 0 {
		t.Fatal("empty update included existing messages", updates)
	}
	call(peerSession, "GET", path+after, nil, "", 404, nil)
	for _, invalid := range []string{"?after_sequence=-1", "?before_sequence=0", "?after_sequence=0&offset=0", "?after_sequence=1&after_sequence=2"} {
		call(studentSession, "GET", path+invalid, nil, "", 400, nil)
	}
	var list struct {
		Items []domain.Conversation `json:"conversations"`
	}
	call(studentSession, "GET", "/api/v1/messages/conversations", nil, "", 200, &list)
	if len(list.Items) != 1 || list.Items[0].UnreadCount != 2 {
		t.Fatal("incoming unread", list)
	}
	call(tutorSession, "GET", "/api/v1/messages/conversations", nil, "", 200, &list)
	if list.Items[0].UnreadCount != 0 {
		t.Fatal("own messages counted unread")
	}
	var result struct {
		Unread int `json:"unread_count"`
	}
	readPath := path + "/read"
	call(studentSession, "POST", readPath, map[string]string{"through_message_id": first.ID}, "", 200, &result)
	if result.Unread != 1 {
		t.Fatal("read consumed unseen message", result)
	}
	afterChatRead := pollChat(studentSession, chat.ListVersion, "&after_sequence="+strconv.FormatInt(second.Sequence, 10))
	if afterChatRead.ListVersion == chat.ListVersion || afterChatRead.Conversations == nil || (*afterChatRead.Conversations)[0].UnreadCount != 1 {
		t.Fatalf("read cursor did not update chat list: %+v", afterChatRead)
	}
	call(studentSession, "POST", readPath, map[string]string{"through_message_id": second.ID}, "", 200, &result)
	if result.Unread != 0 {
		t.Fatal(result)
	}
	call(studentSession, "POST", readPath, map[string]string{"through_message_id": first.ID}, "", 200, &result)
	if result.Unread != 0 {
		t.Fatal("old cursor moved backwards", result)
	}
	for _, body := range []map[string]any{{"through_message_id": first.ID, "last_sequence": 999999}, {"through_message_id": first.ID, "user_id": student.ID}, {"through_message_id": first.ID, "role": "tutor"}} {
		call(studentSession, "POST", readPath, body, "", 400, nil)
	}
	call(studentSession, "POST", readPath, map[string]string{"through_message_id": id()}, "", 404, nil)
	for _, session := range []string{peerSession, adminSession} {
		call(session, "GET", path, nil, "", 404, nil)
		call(session, "POST", readPath, map[string]string{"through_message_id": first.ID}, "", 404, nil)
		call(session, "POST", path, map[string]string{"body": "Foreign"}, id(), 404, nil)
	}
	// A late commit with an earlier wall-clock timestamp must still be unread.
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(t.Context())
	lateID := id()
	var lateSequence int64
	if err = tx.QueryRow(t.Context(), `insert into messages(id,organization_id,conversation_id,author_id,body,idempotency_key)values($1,$2,$3,$4,'Late commit',$5)returning sequence`, lateID, tutor.OrganizationID, conv, tutor.ID, id()).Scan(&lateSequence); err != nil {
		t.Fatal(err)
	}
	call(studentSession, "POST", readPath, map[string]string{"through_message_id": second.ID}, "", 200, &result)
	if err = tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	call(studentSession, "GET", "/api/v1/messages/conversations", nil, "", 200, &list)
	if list.Items[0].UnreadCount != 1 || lateSequence <= second.Sequence {
		t.Fatal("late commit lost unread", list)
	}
	call(tutorSession, "POST", path, map[string]string{"body": strings.Repeat("Ж", 4000)}, id(), 201, nil)
	call(tutorSession, "POST", path, map[string]string{"body": strings.Repeat("Ж", 4001)}, id(), 400, nil)
	// A message from a different conversation cannot advance this cursor.
	_, otherInv, err := st.CreateInvitation(t.Context(), tutor, peer.Email, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = st.AcceptInvitation(t.Context(), peer, otherInv); err != nil {
		t.Fatal(err)
	}
	otherConvs, err := st.ListConversations(t.Context(), peer)
	if err != nil {
		t.Fatal(err)
	}
	otherMessage, err := st.SendMessage(t.Context(), tutor, otherConvs[0].ID, "Other conversation", id())
	if err != nil {
		t.Fatal(err)
	}
	call(studentSession, "POST", readPath, map[string]string{"through_message_id": otherMessage.ID}, "", 404, nil)
	if _, err = pool.Exec(t.Context(), `insert into message_read_cursors(conversation_id,user_id,last_sequence)values($1,$2,$3)`, conv, peer.ID, first.Sequence); err == nil {
		t.Fatal("DB allowed foreign read cursor")
	}
	var incoming domain.Message
	call(studentSession, "POST", path, map[string]string{"body": "Incoming to tutor"}, id(), 201, &incoming)
	roster = loadRoster(roster.RosterVersion)
	if roster.Conversations == nil {
		t.Fatal("incoming message did not refresh roster")
	}
	call(tutorSession, "POST", readPath, map[string]string{"through_message_id": incoming.ID}, "", 200, &result)
	afterRead := loadRoster(roster.RosterVersion)
	if afterRead.RosterVersion == roster.RosterVersion || afterRead.Conversations == nil {
		t.Fatal("cursor advance did not refresh roster")
	}
	for _, conversation := range *afterRead.Conversations {
		if conversation.ID == conv && conversation.UnreadCount != 0 {
			t.Fatal("updated roster contains stale unread count", conversation)
		}
	}
	// New interactions use the same grant and retain the original retry semantics.
	var context domain.ChatContext
	call(studentSession, "GET", path+"/context", nil, "", 200, &context)
	if context.Files == nil {
		t.Fatal("context must return an empty array")
	}
	call(peerSession, "GET", path+"/context", nil, "", 404, nil)
	for _, term := range []string{"повторим дроби", "ПоВТОриМ ДРоБи", "ёжИК"} {
		var match store.ChatSearchResult
		call(studentSession, "POST", path+"/search", map[string]string{"text": term}, "", 200, &match)
		if len(match.Messages) != 1 || match.Messages[0].ID != second.ID || match.Messages[0].Body != second.Body {
			t.Fatalf("case-insensitive Russian search lost the original message for %q", term)
		}
	}
	var found store.ChatSearchResult
	call(studentSession, "POST", path+"/search", map[string]string{"text": "hELLo"}, "", 200, &found)
	if len(found.Messages) != 1 || found.Messages[0].ID != first.ID {
		t.Fatalf("unexpected search results: %+v", found)
	}
	call(peerSession, "POST", path+"/search", map[string]string{"text": "Hello"}, "", 404, nil)
	call(studentSession, "GET", path+"?through_sequence="+strconv.FormatInt(first.Sequence, 10), nil, "", 200, &updates)
	if len(updates.Messages) != 1 || updates.Messages[0].ID != first.ID {
		t.Fatal("jump did not return the requested message")
	}
	quoteNonce := id()
	var quote, quoteReplay domain.Message
	quoteBody := map[string]string{"body": "Reply in conversation", "reply_to_id": first.ID}
	call(studentSession, "POST", path, quoteBody, quoteNonce, 201, &quote)
	call(studentSession, "POST", path, quoteBody, quoteNonce, 201, &quoteReplay)
	if quote.ID != quoteReplay.ID || quote.Reply == nil || quote.Reply.ID != first.ID || quote.Reply.Body != first.Body {
		t.Fatal("quoted message lost on send or replay", quote)
	}
	call(studentSession, "POST", path, map[string]string{"body": quoteBody["body"], "reply_to_id": second.ID}, quoteNonce, 409, nil)
	call(studentSession, "POST", path, map[string]string{"body": quoteBody["body"], "reply_to_id": otherMessage.ID}, id(), 404, nil)
	call(studentSession, "PATCH", path+"/preferences", map[string]bool{"muted": true}, "", 200, nil)
	call(peerSession, "PATCH", path+"/preferences", map[string]bool{"muted": true}, "", 404, nil)
	var muted domain.Message
	call(tutorSession, "POST", path, map[string]string{"body": "Quiet message"}, id(), 201, &muted)
	var delivered bool
	if err := pool.QueryRow(t.Context(), `select exists(select 1 from notifications where user_id=$1 and idempotency_key=$2)`,
		student.ID, "message:"+muted.ID).Scan(&delivered); err != nil || delivered {
		t.Fatal("muted chat created a notification", err)
	}
	call(tutorSession, "GET", path, nil, "", 200, &updates)
	if updates.PeerReadSequence != second.Sequence {
		t.Fatal("peer read cursor not returned to the participant", updates.PeerReadSequence)
	}
	// The same guardian can have independent channels for two children; the link used
	// by family reports alone must never expose or create a private conversation.
	guardian, guardianSession := register(domain.RoleStudent)
	otherGuardian, otherGuardianSession := register(domain.RoleStudent)
	provision := func(child, parent domain.User) (domain.GuardianLink, string) {
		t.Helper()
		link, token, err := st.RequestGuardianInvitation(t.Context(), tutor, child.ID, parent.Email)
		if err != nil {
			t.Fatal(err)
		}
		if err := st.ConfirmGuardianRequest(t.Context(), child, link.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := st.GuardianInvitation(t.Context(), parent, token, true); err != nil {
			t.Fatal(err)
		}
		var relationID string
		if err := pool.QueryRow(t.Context(), "select requested_by_relation_id::text from guardian_links where id=$1", link.ID).Scan(&relationID); err != nil {
			t.Fatal(err)
		}
		grant, err := st.SetGuardianChatGrant(t.Context(), admin.ID, relationID, link.ID, "fixture-consent", "")
		if err != nil {
			t.Fatal(err)
		}
		again, err := st.SetGuardianChatGrant(t.Context(), admin.ID, relationID, link.ID, "fixture-consent", "")
		if err != nil || again != grant {
			t.Fatal("grant replay changed history", err)
		}
		return link, grant
	}
	var contacts struct {
		Items []store.GuardianChatContact `json:"contacts"`
	}
	const contactsPath = "/api/v1/messages/guardian-contacts"
	call(guardianSession, "GET", contactsPath, nil, "", 200, &contacts)
	if len(contacts.Items) != 0 {
		t.Fatal("guardian grants enabled by default", contacts)
	}
	link, grant := provision(student, guardian)
	_, secondGrant := provision(peer, guardian)
	otherLink, otherGrant := provision(student, otherGuardian)
	call(guardianSession, "GET", contactsPath, nil, "", 200, &contacts)
	if len(contacts.Items) != 2 {
		t.Fatal("guardian channels missing or mixed with another guardian", contacts)
	}
	for range 2 {
		revokedID, err := st.SetGuardianChatGrant(t.Context(), admin.ID, relation.ID, otherLink.ID, "fixture-revocation", otherGrant)
		if err != nil || revokedID != otherGrant {
			t.Fatal("operator revoke replay failed", err)
		}
	}
	newOtherGrant, err := st.SetGuardianChatGrant(t.Context(), admin.ID, relation.ID, otherLink.ID, "renewed-fixture-consent", "")
	if err != nil || newOtherGrant == otherGrant {
		t.Fatal("operator grant renewal reused a revoked grant", err)
	}
	if _, err := st.SetGuardianChatGrant(t.Context(), admin.ID, relation.ID, otherLink.ID, "fixture-revocation", otherGrant); err != nil {
		t.Fatal(err)
	}
	call(otherGuardianSession, "POST", contactsPath+"/"+newOtherGrant, nil, "", 200, nil)
	call(guardianSession, "POST", contactsPath+"/"+otherGrant, nil, "", 404, nil)
	call(studentSession, "POST", contactsPath+"/"+grant, nil, "", 404, nil)
	call(adminSession, "POST", contactsPath+"/"+grant, nil, "", 404, nil)
	var familyID [6]string
	var wg sync.WaitGroup
	for i := range familyID {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			id, err := st.StartGuardianChat(t.Context(), guardian, grant)
			if err != nil {
				t.Error(err)
			}
			familyID[i] = id
		}(i)
	}
	wg.Wait()
	for _, id := range familyID {
		if id == "" || id != familyID[0] || id == conv {
			t.Fatalf("concurrent guardian starts created unequal IDs: %v", familyID)
		}
	}
	secondFamilyID, err := st.StartGuardianChat(t.Context(), guardian, secondGrant)
	if err != nil || secondFamilyID == familyID[0] || secondFamilyID == otherConvs[0].ID {
		t.Fatal("guardian history not independently scoped", secondFamilyID, err)
	}
	familyPath := "/api/v1/messages/conversations/" + familyID[0]
	call(tutorSession, "POST", familyPath, map[string]string{"body": "Invitation to a parent meeting"}, id(), 201, nil)
	call(guardianSession, "GET", familyPath, nil, "", 200, &updates)
	if len(updates.Messages) != 1 || updates.Messages[0].AuthorID != tutor.ID {
		t.Fatal("unexpected guardian history", updates)
	}
	call(guardianSession, "POST", familyPath+"/read", map[string]string{"through_message_id": updates.Messages[0].ID}, "", 200, nil)
	call(guardianSession, "GET", familyPath+"/context", nil, "", 200, &context)
	if context.Assignment != nil {
		t.Fatal("guardian received an individual assignment")
	}
	call(guardianSession, "GET", path, nil, "", 404, nil)
	call(studentSession, "GET", familyPath, nil, "", 404, nil)
	call(otherGuardianSession, "GET", familyPath, nil, "", 404, nil)
	call(guardianSession, "POST", familyPath, map[string]string{"body": "Foreign quote", "reply_to_id": second.ID}, id(), 404, nil)
	// Use a fresh unread notification so marking the earlier message read
	// cannot mask a change to the hidden notification after revocation.
	call(tutorSession, "POST", familyPath, map[string]string{"body": "Before revocation"}, id(), 201, nil)
	var noticeID string
	if err := pool.QueryRow(t.Context(), `select id from notifications where user_id=$1 and chat_conversation_id=$2 and read_at is null order by created_at desc,id desc limit 1`, guardian.ID, familyID[0]).Scan(&noticeID); err != nil {
		t.Fatal("missing unread chat notification", err)
	}
	testGuardianSendBeforeRevoke(t, pool, st, student, guardian, link.ID, familyID[0], id())
	call(studentSession, "POST", "/api/v1/family/links/"+link.ID+"/revoke", map[string]string{}, "", 200, nil)
	var page application.MessagesPageView
	call(guardianSession, "GET", "/api/v1/pages/messages?history=1&conversation="+familyID[0], nil, "", 200, &page)
	if page.Selected != nil || page.Thread != nil || page.Context != nil || len(page.Conversations) != 1 || page.Conversations[0].ID != secondFamilyID {
		t.Fatal("revocation not reflected in the page view")
	}
	call(guardianSession, "GET", "/api/v1/pages/messages?history=1&conversation="+secondFamilyID, nil, "", 200, &page)
	if page.Selected == nil || page.Selected.ID != secondFamilyID || page.Thread == nil || page.Context == nil {
		t.Fatal("the second child's independent channel is no longer available")
	}
	call(guardianSession, "POST", "/api/v1/notifications/"+noticeID+"/read", nil, "", 404, nil)
	call(guardianSession, "POST", "/api/v1/notifications/mark-all-read", nil, "", 200, nil)
	var stillUnread bool
	if err := pool.QueryRow(t.Context(), `select read_at is null from notifications where id=$1`, noticeID).Scan(&stillUnread); err != nil || !stillUnread {
		t.Fatalf("hidden notification changed after revocation: %v", err)
	}
	call(guardianSession, "GET", familyPath, nil, "", 404, nil)
	call(guardianSession, "GET", familyPath+"/context", nil, "", 404, nil)
	call(guardianSession, "POST", familyPath+"/search", map[string]string{"text": "meeting"}, "", 404, nil)
	call(guardianSession, "POST", familyPath, map[string]string{"body": "After revocation"}, id(), 404, nil)
	call(guardianSession, "GET", "/api/v1/messages/conversations/"+secondFamilyID, nil, "", 200, nil)
	call(studentSession, "GET", path, nil, "", 200, nil)
	var notifications []domain.Notification
	notifications, err = st.ListNotifications(t.Context(), guardian)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range notifications {
		if event.Href == "/messages?conversation="+familyID[0] {
			t.Fatal("revoked guardian channel still appeared in notifications", event)
		}
	}
	_, renewed := provision(student, guardian)
	newFamilyID, err := st.StartGuardianChat(t.Context(), guardian, renewed)
	if err != nil || newFamilyID == familyID[0] {
		t.Fatal("renewing a family link restored private history", newFamilyID, err)
	}
	call(guardianSession, "GET", "/api/v1/messages/conversations/"+newFamilyID, nil, "", 200, &updates)
	if len(updates.Messages) != 0 {
		t.Fatal("new family grant inherited previous messages")
	}
	// The first message is past five search windows; a window without a hit
	// still returns a cursor, and jumping uses the server sequence rather than offsets.
	if _, err := pool.Exec(t.Context(), `insert into messages(id,organization_id,conversation_id,author_id,body,idempotency_key)
		select gen_random_uuid(),$1,$2,$3,'Long history fixture',gen_random_uuid()::text from generate_series(1,5000)`,
		tutor.OrganizationID, conv, tutor.ID); err != nil {
		t.Fatal(err)
	}
	found = store.ChatSearchResult{}
	for i, cursor := 0, int64(0); ; i++ {
		if i >= 7 {
			t.Fatal("search cursor did not reach old history")
		}
		call(studentSession, "POST", path+"/search", map[string]any{"text": "Hello", "before_sequence": cursor}, "", 200, &found)
		if len(found.Messages) > 0 {
			if len(found.Messages) != 1 || found.Messages[0].ID != first.ID {
				t.Fatal("history search returned the wrong message", found)
			}
			break
		}
		if found.Before == 0 || (cursor > 0 && found.Before >= cursor) {
			t.Fatal("non-monotone search cursor", found.Before, cursor)
		}
		cursor = found.Before
		found = store.ChatSearchResult{}
	}
	endPath := "/api/v1/relations/" + relation.ID + "/end"
	call(peerSession, "POST", endPath, nil, "", 404, nil)
	call(adminSession, "POST", endPath, nil, "", 403, nil)
	call(studentSession, "POST", endPath, nil, "", 204, nil)
	afterEnd := loadRoster(afterRead.RosterVersion)
	if afterEnd.RosterVersion == afterRead.RosterVersion || afterEnd.Conversations == nil ||
		len(*afterEnd.Conversations) != 2 || (*afterEnd.Conversations)[0].ID == conv {
		t.Fatal("ended relation did not refresh roster", afterEnd)
	}
	endedChat := pollChat(studentSession, afterChatRead.ListVersion, "")
	if endedChat.Thread != nil || endedChat.Conversations == nil || len(*endedChat.Conversations) != 0 {
		t.Fatalf("ended chat still accessible: %+v", endedChat)
	}
	call(studentSession, "GET", path, nil, "", 404, nil)
	call(studentSession, "POST", path+"/search", map[string]string{"text": "Hello"}, "", 404, nil)
	call(studentSession, "GET", path+"/context", nil, "", 404, nil)
	call(studentSession, "POST", readPath, map[string]string{"through_message_id": lateID}, "", 404, nil)
	call(tutorSession, "POST", path, map[string]string{"body": "Revoked"}, id(), 404, nil)
	call(studentSession, "GET", "/api/v1/messages/conversations", nil, "", 200, &list)
	if len(list.Items) != 0 {
		t.Fatal("ended conversation still listed", list)
	}

	t.Run("page searches and opens a dialog past the first hundred", func(t *testing.T) {
		const pagePath = "/api/v1/pages/messages"
		_, err := pool.Exec(t.Context(), `with students as (
			insert into users (id,organization_id,email,display_name,role)
			select gen_random_uuid(),$1,gen_random_uuid()||'@example.test',
			  case when n=1 then 'Последний ученик' else 'Контакт '||n end,'student'
			from generate_series(1,150) n returning id,display_name
		), new_links as (
			insert into relations(id,organization_id,tutor_id,student_id,status)
			select gen_random_uuid(),$1,$2,id,'active' from students returning id,student_id
		)
		insert into conversations (id,organization_id,relation_id,tutor_id,student_id,created_at)
		select gen_random_uuid(),$1,r.id,$2,r.student_id,
		  case when u.display_name='Последний ученик' then '2000-01-01'::timestamptz else now() end
		from new_links r join students u on u.id=r.student_id`, tutor.OrganizationID, tutor.ID)
		if err != nil {
			t.Fatal(err)
		}
		var target string
		if err := pool.QueryRow(t.Context(), `select c.id::text from conversations c join users u on u.id=c.student_id
			where c.tutor_id=$1 and u.display_name='Последний ученик'`, tutor.ID).Scan(&target); err != nil {
			t.Fatal(err)
		}
		var first, second, found, forbidden application.MessagesPageView
		call(tutorSession, "GET", pagePath+"?history=1&conversation="+target, nil, "", 200, &first)
		if len(first.Conversations) != 100 || first.NextCursor == "" || first.Selected == nil || first.Selected.ID != target || first.Thread == nil {
			t.Fatal("direct link depends on the first page")
		}
		call(tutorSession, "GET", pagePath+"?cursor="+url.QueryEscape(first.NextCursor), nil, "", 200, &second)
		seen := map[string]bool{}
		for _, record := range append(first.Conversations, second.Conversations...) {
			if seen[record.ID] {
				t.Fatal("duplicate across pages")
			}
			seen[record.ID] = true
		}
		if len(seen) < 150 || !seen[target] || second.NextCursor != "" {
			t.Fatal("missing last contact")
		}
		call(tutorSession, "GET", pagePath+"?q="+url.QueryEscape("последний ученик"), nil, "", 200, &found)
		if len(found.Conversations) != 1 || found.Conversations[0].ID != target {
			t.Fatal("search missed the last contact")
		}
		call(guardianSession, "GET", pagePath+"?history=1&conversation="+target, nil, "", 200, &forbidden)
		if forbidden.Selected != nil || forbidden.Thread != nil || forbidden.Context != nil {
			t.Fatal("foreign history leaked")
		}
	})

	t.Run("family contact search and pagination are scoped to active grants", func(t *testing.T) {
		_, err := pool.Exec(t.Context(), `with links as (
			insert into guardian_links(organization_id,student_id,guardian_email,guardian_id,token_hash,status,
				accepted_at,student_confirmed_at,requested_by_relation_id)
			select r.organization_id,r.student_id,$3,$4,gen_random_uuid(),'active',now(),now(),r.id
			from relations r join users u on u.id=r.student_id
			where r.tutor_id=$2 and r.organization_id=$1 and r.status='active'
				and (u.display_name like 'Контакт %' or u.display_name='Последний ученик')
			returning id,requested_by_relation_id,guardian_id
		)
		insert into guardian_chat_grants(relation_id,guardian_link_id,guardian_id)
		select requested_by_relation_id,id,guardian_id from links`,
			tutor.OrganizationID, tutor.ID, guardian.Email, guardian.ID)
		if err != nil {
			t.Fatal(err)
		}
		var first, second, found, denied store.GuardianChatContactPage
		filter := contactsPath + "?q=" + url.QueryEscape("контакт")
		call(guardianSession, "GET", filter, nil, "", 200, &first)
		if len(first.Contacts) != 100 || first.NextCursor == "" {
			t.Fatal("expected a full page and a cursor")
		}
		call(guardianSession, "GET", filter+"&cursor="+url.QueryEscape(first.NextCursor), nil, "", 200, &second)
		seen := map[string]bool{}
		for _, contact := range append(first.Contacts, second.Contacts...) {
			if seen[contact.ID] {
				t.Fatal("duplicate family contact")
			}
			seen[contact.ID] = true
		}
		if len(seen) != 149 || second.NextCursor != "" {
			t.Fatal("missing family contacts")
		}
		target := contactsPath + "?q=" + url.QueryEscape("последний ученик")
		call(guardianSession, "GET", target, nil, "", 200, &found)
		if len(found.Contacts) != 1 || found.Contacts[0].StudentName != "Последний ученик" {
			t.Fatal("contact not found by child name")
		}
		call(otherGuardianSession, "GET", target, nil, "", 200, &denied)
		if len(denied.Contacts) != 0 {
			t.Fatal("third party can discover the contact")
		}
		call(guardianSession, "GET", contactsPath+"?cursor=invalid", nil, "", 400, nil)
	})

	t.Run("notification summary counts all unread and versions the visible entries", func(t *testing.T) {
		const summaryPath = "/api/v1/dashboard?include=notification_summary"
		loadSummary := func(session string) domain.NotificationSummary {
			t.Helper()
			var response dashboardResponse
			call(session, "GET", summaryPath, nil, "", 200, &response)
			if response.NotificationSummary == nil || response.Notifications != nil {
				t.Fatalf("expected summary only: %+v", response)
			}
			return *response.NotificationSummary
		}
		before := loadSummary(tutorSession)
		other := loadSummary(studentSession)
		if _, err := pool.Exec(t.Context(), `insert into notifications(id,organization_id,user_id,title,body,href,idempotency_key,created_at)
			select gen_random_uuid(),$1,$2,'Fixture','Notification','/tasks','summary-test-'||n,now()+n*interval '1 second'
			from generate_series(1,35) n`, tutor.OrganizationID, tutor.ID); err != nil {
			t.Fatal(err)
		}
		unread := loadSummary(tutorSession)
		if unread.Unread != before.Unread+35 || unread.Version == before.Version || loadSummary(studentSession) != other {
			t.Fatalf("unexpected notification summary: before=%+v after=%+v", before, unread)
		}
		items, err := st.ListNotifications(t.Context(), tutor)
		if err != nil || len(items) != 30 {
			t.Fatal(err, items)
		}
		call(tutorSession, "POST", "/api/v1/notifications/"+items[0].ID+"/read", nil, "", 200, nil)
		after := loadSummary(tutorSession)
		if after.Unread != unread.Unread-1 || after.Version == unread.Version {
			t.Fatalf("marking a visible notification did not update both fields: %+v", after)
		}
	})
}

// Hold the conversation row so the send transaction stops after locking the grant.
// Wait for PostgreSQL to confirm both blocking relationships before releasing it.
func testGuardianSendBeforeRevoke(t *testing.T, pool *pgxpool.Pool, st *store.Store, student, guardian domain.User, link, conversation, nonce string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	barrier, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer barrier.Rollback(ctx)
	var barrierPID int
	if err := barrier.QueryRow(ctx, "select pg_backend_pid()").Scan(&barrierPID); err != nil {
		t.Fatal(err)
	}
	if _, err := barrier.Exec(ctx, "select id from conversations where id=$1 for update", conversation); err != nil {
		t.Fatal(err)
	}

	sent := make(chan error, 1)
	go func() {
		_, err := st.SendChatMessage(ctx, guardian, conversation, domain.MessageInput{Body: "Racing send before revoke"}, nonce)
		sent <- err
	}()
	waitForBlocked := func(blocker int, operation string) int {
		t.Helper()
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		for {
			var pid int
			err := pool.QueryRow(ctx, `select coalesce(min(pid),0) from pg_stat_activity
				where $1=any(pg_blocking_pids(pid)) and strpos(lower(query),$2)>0`, blocker, operation).Scan(&pid)
			if err != nil {
				t.Fatal(err)
			}
			if pid > 0 {
				return pid
			}
			select {
			case <-ctx.Done():
				t.Fatal("missing blocked operation", operation)
			case <-ticker.C:
			}
		}
	}
	sendPID := waitForBlocked(barrierPID, "insert into messages")
	revoked := make(chan error, 1)
	go func() { revoked <- st.RevokeGuardianLink(ctx, student, link) }()
	waitForBlocked(sendPID, "update guardian_links")
	if err := barrier.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-sent; err != nil {
		t.Fatal(err)
	}
	if err := <-revoked; err != nil {
		t.Fatal(err)
	}
	if _, err := st.SendChatMessage(ctx, guardian, conversation, domain.MessageInput{Body: "Racing send before revoke"}, nonce); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("replayed send accepted after revocation: %v", err)
	}
}
