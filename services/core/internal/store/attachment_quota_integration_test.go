package store

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"io/fs"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/objectstorage"
	"tutor-platform/services/core/internal/platform"
)

type unavailableAttachmentDeletion struct{ objectstorage.ObjectStorage }

func (unavailableAttachmentDeletion) Delete(context.Context, string) error {
	return fs.ErrPermission
}

func TestAttachmentQuotasPostgres(t *testing.T) {
	ctx := t.Context()
	st := postgresTestStore(t, ctx)
	db := st.db
	objects, err := objectstorage.NewFilesystem(filepath.Join(t.TempDir(), "attachments"))
	if err != nil {
		t.Fatal(err)
	}
	defer objects.Close()
	st.objects = objects
	id := func(t *testing.T) string {
		t.Helper()
		value, err := platform.NewUUID()
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	exec := func(t *testing.T, query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	organization := func(t *testing.T) string {
		t.Helper()
		org := id(t)
		exec(t, "insert into organizations(id,name) values ($1,'Quota test')", org)
		return org
	}
	actor := func(t *testing.T, org string, role domain.Role) domain.User {
		t.Helper()
		user := domain.User{ID: id(t), OrganizationID: org, Role: role, DisplayName: "Quota test"}
		exec(t, "insert into users(id,organization_id,email,display_name,role) values ($1,$2,$3,$4,$5)",
			user.ID, org, user.ID+"@example.test", user.DisplayName, string(role))
		return user
	}
	conversation := func(t *testing.T, tutor, student domain.User) string {
		t.Helper()
		rel, conversation := id(t), id(t)
		exec(t, `insert into relations(id,organization_id,tutor_id,student_id,status) values ($1,$2,$3,$4,'active')`,
			rel, tutor.OrganizationID, tutor.ID, student.ID)
		exec(t, `insert into conversations(id,organization_id,relation_id,tutor_id,student_id) values ($1,$2,$3,$4,$5)`,
			conversation, tutor.OrganizationID, rel, tutor.ID, student.ID)
		return conversation
	}
	seedSources := func(t *testing.T, user domain.User, count int, size int64) {
		t.Helper()
		// Small metadata fixtures stand in for files already present before
		// an upload. No giant files are needed to exercise the byte ceilings.
		exec(t, `insert into pdf_imports(organization_id,author_id,filename,source_key,sha256,source_bytes,rights_status,license,source_label,request_id,request_hash,status)
			select $1,$2,'quota-fixture.pdf',encode(sha256(gen_random_uuid()::text::bytea),'hex'),repeat('a',64),$3,'own','fixture','fixture',gen_random_uuid(),'test','needs_review'
			from generate_series(1,$4::int)`, user.OrganizationID, user.ID, size, count)
	}
	usage := func(t *testing.T, org, user string) (files, size int64) {
		t.Helper()
		err := db.QueryRow(ctx, `select files,bytes from attachment_usage where organization_id=$1
			and owner_id is not distinct from nullif($2,'')::uuid`, org, user).Scan(&files, &size)
		if err != nil {
			t.Fatal(err)
		}
		return files, size
	}
	race := func(t *testing.T, operations ...func() error) {
		t.Helper()
		start := make(chan struct{})
		results := make([]error, len(operations))
		var wg sync.WaitGroup
		for i, run := range operations {
			wg.Go(func() { <-start; results[i] = run() })
		}
		close(start)
		wg.Wait()
		var allowed, blocked int
		for _, err := range results {
			switch {
			case err == nil:
				allowed++
			case errors.Is(err, apperr.ErrAttachmentQuota):
				blocked++
			default:
				t.Fatalf("unexpected concurrent upload result: %v", err)
			}
		}
		if allowed != 1 || blocked != len(results)-1 {
			t.Fatalf("concurrent results = %v", results)
		}
	}

	var imageBytes bytes.Buffer
	if err = png.Encode(&imageBytes, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	photo := AssignmentFileInput{Filename: "fixture.png", Data: imageBytes.Bytes()}
	createAssignment := func(ctx context.Context, tutor, student domain.User, images ...AssignmentFileInput) (domain.Assignment, error) {
		return st.CreateAssignment(ctx, tutor, student.ID, "Fixture", "", "", "Upload fixture", time.Now().Add(time.Hour), 10, images...)
	}

	t.Run("one remaining file shared by chat and assignments", func(t *testing.T) {
		org := organization(t)
		tutor, student := actor(t, org, domain.RoleTutor), actor(t, org, domain.RoleStudent)
		conv := conversation(t, tutor, student)
		seedSources(t, tutor, 498, 1)
		key := id(t)
		file, err := st.UploadChatFile(ctx, tutor, conv, "existing.txt", []byte("a"), key)
		if err != nil {
			t.Fatal(err)
		}
		secondKey := id(t)
		race(t,
			func() error {
				_, err := st.UploadChatFile(ctx, tutor, conv, "other.txt", []byte("a"), secondKey)
				return err
			},
			func() error {
				_, err := createAssignment(ctx, tutor, student, photo)
				return err
			},
		)
		again, err := st.UploadChatFile(ctx, tutor, conv, "existing.txt", []byte("a"), key)
		if err != nil || again.ID != file.ID {
			t.Fatalf("replay at quota = %v, %v", again, err)
		}
		if files, _ := usage(t, org, tutor.ID); files != 500 {
			t.Fatalf("owner file count = %d", files)
		}
		if err = st.DeleteChatFile(ctx, tutor, conv, file.ID); err != nil {
			t.Fatal(err)
		}
		if files, _ := usage(t, org, tutor.ID); files != 499 {
			t.Fatalf("owner file count after cancellation = %d", files)
		}
	})
	t.Run("one remaining byte shared by different users", func(t *testing.T) {
		const maximum = 2 << 30
		const sourceSize = 5 << 20
		org := organization(t)
		for range 8 {
			seedSources(t, actor(t, org, domain.RoleTutor), 50, sourceSize)
		}
		legacyOwner := actor(t, org, domain.RoleTutor)
		seedSources(t, legacyOwner, 9, sourceSize)
		seedSources(t, legacyOwner, 1, maximum-409*sourceSize-1)
		tutor, student := actor(t, org, domain.RoleTutor), actor(t, org, domain.RoleStudent)
		conv := conversation(t, tutor, student)
		tutorRequest, studentRequest := id(t), id(t)
		race(t,
			func() error {
				_, err := st.UploadChatFile(ctx, tutor, conv, "tutor.txt", []byte("a"), tutorRequest)
				return err
			},
			func() error {
				_, err := st.UploadChatFile(ctx, student, conv, "student.txt", []byte("b"), studentRequest)
				return err
			},
		)
		if files, size := usage(t, org, ""); files != 411 || size != maximum {
			t.Fatalf("organization usage = %d files, %d bytes", files, size)
		}
	})
	t.Run("resubmission replaces prior files in one transaction", func(t *testing.T) {
		org := organization(t)
		tutor, student := actor(t, org, domain.RoleTutor), actor(t, org, domain.RoleStudent)
		conversation(t, tutor, student)
		seedSources(t, student, 498, 1)
		assignment, err := createAssignment(ctx, tutor, student)
		if err != nil {
			t.Fatal(err)
		}
		submitted, err := st.SubmitAssignmentAtRevision(ctx, student, assignment.ID, "first", 0, photo, photo)
		if err != nil || len(submitted.Files) != 2 {
			t.Fatalf("initial attachments = %v, %v", submitted.Files, err)
		}
		if _, err = st.GradeAssignmentAtRevision(ctx, tutor, assignment.ID, 0, "revise", true, 1); err != nil {
			t.Fatal(err)
		}
		replacement, err := st.SubmitAssignmentAtRevision(ctx, student, assignment.ID, "second", 1, photo)
		if err != nil || len(replacement.Files) != 1 {
			t.Fatalf("replacement = %v, %v", replacement.Files, err)
		}
		if files, _ := usage(t, org, student.ID); files != 499 {
			t.Fatalf("quota after replacement = %d files", files)
		}
		if _, _, err = st.DownloadAssignmentFile(ctx, tutor, assignment.ID, submitted.Files[0].ID); !errors.Is(err, apperr.ErrNotFound) {
			t.Fatalf("replaced file URL = %v", err)
		}
		if _, _, err = st.DownloadAssignmentFile(ctx, tutor, assignment.ID, replacement.Files[0].ID); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("expired drafts release quota without a new upload", func(t *testing.T) {
		org := organization(t)
		tutor, student := actor(t, org, domain.RoleTutor), actor(t, org, domain.RoleStudent)
		conv := conversation(t, tutor, student)
		upload := func(filename string) string {
			t.Helper()
			file, err := st.UploadChatFile(ctx, tutor, conv, filename, []byte("a"), id(t))
			if err != nil {
				t.Fatal(err)
			}
			return file.ID
		}
		expired := upload("expired.txt")
		attached := upload("attached.txt")
		pending := upload("pending.txt")
		if _, err := st.SendChatMessage(ctx, tutor, conv, domain.MessageInput{FileID: attached}, id(t)); err != nil {
			t.Fatal(err)
		}
		var objectKey string
		if err := db.QueryRow(ctx, `select object_key from chat_files where id=$1`, expired).Scan(&objectKey); err != nil {
			t.Fatal(err)
		}
		exec(t, `update chat_files set expires_at=clock_timestamp()-interval '1 hour' where id in ($1,$2)`, expired, attached)
		if err := st.expireChatFileDrafts(ctx); err != nil {
			t.Fatal(err)
		}
		if files, size := usage(t, org, tutor.ID); files != 2 || size != 2 {
			t.Fatalf("owner usage after expiration = %d files, %d bytes", files, size)
		}
		if files, size := usage(t, org, ""); files != 2 || size != 2 {
			t.Fatalf("organization usage after expiration = %d files, %d bytes", files, size)
		}
		if _, _, err := st.OpenChatFile(ctx, tutor, conv, expired); !errors.Is(err, apperr.ErrNotFound) {
			t.Fatalf("expired draft download = %v", err)
		}
		unavailable := NewWithPDF(db, unavailableAttachmentDeletion{objects}, nil)
		if err := unavailable.removeQueuedChatFiles(ctx); !errors.Is(err, fs.ErrPermission) {
			t.Fatalf("unavailable storage deletion = %v", err)
		}
		var deferred bool
		if err := db.QueryRow(ctx, `select retry_at>statement_timestamp() from chat_file_removals where object_key=$1`, objectKey).Scan(&deferred); err != nil || !deferred {
			t.Fatalf("object deletion retry deferred = %v, %v", deferred, err)
		}
		exec(t, `update chat_file_removals set retry_at=statement_timestamp() where object_key=$1`, objectKey)
		if err := st.removeQueuedChatFiles(ctx); err != nil {
			t.Fatal(err)
		}
		if reader, err := objects.Open(ctx, objectKey); !errors.Is(err, fs.ErrNotExist) {
			if err == nil {
				_ = reader.Close()
			}
			t.Fatalf("expired object = %v", err)
		}
		for _, fileID := range []string{attached, pending} {
			_, reader, err := st.OpenChatFile(ctx, tutor, conv, fileID)
			if err != nil {
				t.Fatalf("retained file %s = %v", fileID, err)
			}
			if err = reader.Close(); err != nil {
				t.Fatal(err)
			}
		}
	})
}
