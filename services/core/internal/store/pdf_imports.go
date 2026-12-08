package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"image/draw"
	"image/png"
	"io"
	"io/fs"
	"log/slog"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/pdfextract"
	"tutor-platform/services/core/internal/platform"
)

const pdfOwner = `p.organization_id=$2 and p.author_id=$3`
const pdfImportMetadataJSON = `((to_jsonb(p)-'organization_id'-'author_id'-'source_key'-'request_id'-'request_hash'-'lease_until'-'lease_token'-'extraction_attempts'-'download_verified')
 || jsonb_build_object('original_available',p.download_verified))`
const pdfImportJSON = pdfImportMetadataJSON + ` || jsonb_build_object(
 'pages',coalesce((select jsonb_agg(to_jsonb(pg)-'import_id'-'reviewed_by' order by number) from pdf_pages pg where pg.import_id=p.id),'[]'::jsonb)` + pdfImportAssetsJSON
const pdfEditorSourceJSON = pdfImportMetadataJSON + ` || jsonb_build_object(
 'pages',coalesce((select jsonb_agg(jsonb_build_object(
 'number',pg.number,'image_id',pg.image_id,'ocr_required',pg.ocr_required,'reviewed_at',pg.reviewed_at)
 order by pg.number) from pdf_pages pg where pg.import_id=p.id),'[]'::jsonb)` + pdfImportAssetsJSON
const pdfImportAssetsJSON = `,
 'assets',coalesce((select jsonb_agg(to_jsonb(a)-'import_id'-'object_key'-'sha256' order by page_number,kind,ordinal) from pdf_assets a where a.import_id=p.id),'[]'::jsonb),
 'lesson_ids',coalesce((select jsonb_agg(lesson_id) from pdf_lesson_sources where import_id=p.id),'[]'::jsonb))`

func (s *Store) ImportPDF(ctx context.Context, actor domain.User, in domain.PDFImportInput) (domain.PDFImport, error) {
	if actor.Role != domain.RoleTutor {
		return domain.PDFImport{}, apperr.ErrForbidden
	}
	if s.objects == nil || s.pdf == nil {
		return domain.PDFImport{}, apperr.ErrInvalidState
	}
	if !platform.ValidUUID(in.RequestID) || len(in.Filename) > 200 || filepath.Base(in.Filename) != in.Filename || strings.ContainsAny(in.Filename, "\\\x00") || !strings.EqualFold(filepath.Ext(in.Filename), ".pdf") ||
		(in.RightsStatus != "own" && in.RightsStatus != "permission" && in.RightsStatus != "open_license") || strings.TrimSpace(in.SourceLabel) == "" || len(in.SourceLabel) > 1000 || strings.TrimSpace(in.License) == "" || len(in.License) > 1000 ||
		len(in.DataBase64) > base64.StdEncoding.EncodedLen(pdfextract.MaxPDFBytes) {
		return domain.PDFImport{}, apperr.ErrBadRequest
	}
	data, err := base64.StdEncoding.Strict().DecodeString(in.DataBase64)
	if err != nil || len(data) > pdfextract.MaxPDFBytes || !bytes.HasPrefix(data, []byte("%PDF-")) {
		return domain.PDFImport{}, apperr.ErrBadRequest
	}
	payload, _ := json.Marshal(in)
	sum := sha256.Sum256(payload)
	hash := hex.EncodeToString(sum[:])
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return domain.PDFImport{}, err
	}
	defer tx.Rollback(ctx)
	// Per-author lock serializes quota checks and idempotent uploads, including concurrent requests.
	if _, err = tx.Exec(ctx, `select pg_advisory_xact_lock(hashtextextended($1,9))`, actor.ID); err != nil {
		return domain.PDFImport{}, err
	}
	var id, oldHash string
	err = tx.QueryRow(ctx, `select id::text,request_hash from pdf_imports where author_id=$1 and request_id=$2`, actor.ID, in.RequestID).Scan(&id, &oldHash)
	if err == nil {
		if oldHash != hash {
			return domain.PDFImport{}, apperr.ErrConflict
		}
		return s.getPDF(ctx, tx, actor, id)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return domain.PDFImport{}, err
	}
	var allowed bool
	if err = tx.QueryRow(ctx, `select count(*)<100 and coalesce(sum(source_bytes),0)+$2<=104857600 from pdf_imports where author_id=$1`, actor.ID, len(data)).Scan(&allowed); err != nil {
		return domain.PDFImport{}, err
	}
	if !allowed {
		return domain.PDFImport{}, apperr.ErrInvalidState
	}
	if err = s.pdfStorageQuota(ctx, tx, actor.ID, int64(len(data))); err != nil {
		return domain.PDFImport{}, err
	}
	obj, err := s.objects.Put(ctx, bytes.NewReader(data), pdfextract.MaxPDFBytes)
	if err != nil {
		return domain.PDFImport{}, err
	}
	committed := false
	defer func() {
		if !committed {
			s.cleanupPDFObjects(tx, actor.ID, []string{obj.Key})
		}
	}()
	err = tx.QueryRow(ctx, `insert into pdf_imports(organization_id,author_id,filename,source_key,sha256,source_bytes,rights_status,license,source_label,request_id,request_hash,status) values($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,'queued') returning id::text`, actor.OrganizationID, actor.ID, in.Filename, obj.Key, obj.SHA256, obj.Size, in.RightsStatus, in.License, in.SourceLabel, in.RequestID, hash).Scan(&id)
	if err != nil {
		return domain.PDFImport{}, catalogError(err)
	}
	if err = insertAudit(ctx, tx, actor, "pdf.imported", "pdf_import", id, map[string]any{"bytes": obj.Size}); err != nil {
		return domain.PDFImport{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return domain.PDFImport{}, catalogError(err)
	}
	committed = true
	wakeWorker(s.pdfWake)
	return s.GetPDFImport(ctx, actor, id)
}
func validatePDFResource(actor domain.User, id string) error {
	if actor.Role != domain.RoleTutor {
		return apperr.ErrForbidden
	}
	if !platform.ValidUUID(id) {
		return apperr.ErrBadRequest
	}
	return nil
}

func (s *Store) getPDF(ctx context.Context, q catalogQuerier, actor domain.User, id string) (domain.PDFImport, error) {
	if err := validatePDFResource(actor, id); err != nil {
		return domain.PDFImport{}, err
	}
	return catalogJSON[domain.PDFImport](ctx, q, `select `+pdfImportJSON+` from pdf_imports p where p.id=$1 and `+pdfOwner, id, actor.OrganizationID, actor.ID)
}

func (s *Store) checkPDFOwner(ctx context.Context, actor domain.User, id string) error {
	if err := validatePDFResource(actor, id); err != nil {
		return err
	}
	var owned bool
	return catalogError(s.db.QueryRow(ctx, `select true from pdf_imports p where p.id=$1 and `+pdfOwner, id, actor.OrganizationID, actor.ID).Scan(&owned))
}

func (s *Store) GetPDFPage(ctx context.Context, actor domain.User, id string, number int) (domain.PDFPage, error) {
	if err := validatePDFResource(actor, id); err != nil {
		return domain.PDFPage{}, err
	}
	if number < 1 || number > pdfextract.MaxPages {
		return domain.PDFPage{}, apperr.ErrBadRequest
	}
	return catalogJSON[domain.PDFPage](ctx, s.db, `select to_jsonb(pg)-'import_id'-'reviewed_by'
 from pdf_pages pg join pdf_imports p on p.id=pg.import_id
 where p.id=$1 and `+pdfOwner+` and pg.number=$4`, id, actor.OrganizationID, actor.ID, number)
}
func (s *Store) GetPDFImport(ctx context.Context, actor domain.User, id string) (domain.PDFImport, error) {
	return s.getPDF(ctx, s.db, actor, id)
}
func (s *Store) ListPDFImports(ctx context.Context, actor domain.User, f domain.CatalogFilter) (domain.CatalogPage[domain.PDFImport], error) {
	if actor.Role != domain.RoleTutor {
		return domain.CatalogPage[domain.PDFImport]{}, apperr.ErrForbidden
	}
	if err := ValidateCatalogFilter(&f); err != nil {
		return domain.CatalogPage[domain.PDFImport]{}, err
	}
	return catalogJSON[domain.CatalogPage[domain.PDFImport]](ctx, s.db, `with eligible as(select p.id,p.created_at,`+pdfImportMetadataJSON+` || jsonb_build_object('pages','[]'::jsonb,'assets','[]'::jsonb,'lesson_ids','[]'::jsonb) item from pdf_imports p where p.organization_id=$1 and p.author_id=$2),page as(select * from eligible order by created_at desc,id limit $3 offset $4) select jsonb_build_object('items',coalesce((select jsonb_agg(item order by created_at desc,id) from page),'[]'::jsonb),'total',(select count(*) from eligible),'limit',$3::int,'offset',$4::int)`, actor.OrganizationID, actor.ID, f.Limit, f.Offset)
}
func (s *Store) PDFOriginal(ctx context.Context, actor domain.User, id string) (io.ReadCloser, error) {
	if err := validatePDFResource(actor, id); err != nil {
		return nil, err
	}
	if s.objects == nil {
		return nil, apperr.ErrInvalidState
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	var key, checksum string
	var size int64
	if err = tx.QueryRow(ctx, `select p.source_key,p.source_bytes,p.sha256 from pdf_imports p where p.id=$1 and `+pdfOwner+` and p.download_verified`,
		id, actor.OrganizationID, actor.ID).Scan(&key, &size, &checksum); err != nil {
		return nil, catalogError(err)
	}
	data, err := s.readPDFObject(ctx, key, size, checksum)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, apperr.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if err = insertAudit(ctx, tx, actor, "pdf.original_downloaded", "pdf_import", id, nil); err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		return nil, err
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

func (s *Store) readPDFObject(ctx context.Context, key string, size int64, checksum string) ([]byte, error) {
	if size < 1 || size > pdfextract.MaxPDFBytes {
		return nil, errors.New("invalid stored PDF object size")
	}
	body, err := s.objects.Open(ctx, key)
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(body, size+1))
	if err = errors.Join(err, body.Close()); err != nil {
		return nil, err
	}
	hash := sha256.Sum256(data)
	if int64(len(data)) != size || hex.EncodeToString(hash[:]) != checksum {
		return nil, errors.New("stored PDF object failed integrity verification")
	}
	return data, nil
}

func (s *Store) CropPDFFigure(ctx context.Context, actor domain.User, id string, page, x, y, width, height int) (domain.PDFImport, error) {
	if _, err := s.CropPDFFigureAsset(ctx, actor, id, page, x, y, width, height); err != nil {
		return domain.PDFImport{}, err
	}
	return s.GetPDFImport(ctx, actor, id)
}

func (s *Store) CropPDFFigureAsset(ctx context.Context, actor domain.User, id string, page, x, y, width, height int) (domain.PDFAsset, error) {
	if err := s.checkPDFOwner(ctx, actor, id); err != nil {
		return domain.PDFAsset{}, err
	}
	if s.objects == nil {
		return domain.PDFAsset{}, apperr.ErrInvalidState
	}
	if page < 1 || page > 10 || x < 0 || y < 0 || width < 1 || height < 1 || x > 3000 || y > 3000 || width > 3000 || height > 3000 {
		return domain.PDFAsset{}, apperr.ErrBadRequest
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return domain.PDFAsset{}, err
	}
	defer tx.Rollback(ctx)
	var locked bool
	if err = tx.QueryRow(ctx, `select true from pdf_imports where id=$1 for update`, id).Scan(&locked); err != nil {
		return domain.PDFAsset{}, err
	}
	var key, checksum string
	var size int64
	if err = tx.QueryRow(ctx, `select a.object_key,a.bytes,a.sha256 from pdf_pages pg join pdf_assets a on a.id=pg.image_id where pg.import_id=$1 and pg.number=$2`, id, page).Scan(&key, &size, &checksum); err != nil {
		return domain.PDFAsset{}, catalogError(err)
	}
	var ordinal int
	if err = tx.QueryRow(ctx, `select coalesce(max(ordinal),-1)+1 from pdf_assets where import_id=$1 and kind='figure'`, id).Scan(&ordinal); err != nil {
		return domain.PDFAsset{}, err
	}
	if ordinal >= 64 {
		return domain.PDFAsset{}, apperr.ErrInvalidState
	}
	source, err := s.readPDFObject(ctx, key, size, checksum)
	if err != nil {
		return domain.PDFAsset{}, err
	}
	img, err := png.Decode(bytes.NewReader(source))
	if err != nil {
		return domain.PDFAsset{}, err
	}
	rect := image.Rect(x, y, x+width, y+height)
	if !rect.In(img.Bounds()) {
		return domain.PDFAsset{}, apperr.ErrBadRequest
	}
	crop := image.NewNRGBA(image.Rect(0, 0, width, height))
	draw.Draw(crop, crop.Bounds(), img, rect.Min, draw.Src)
	var data bytes.Buffer
	if err = png.Encode(&data, crop); err != nil {
		return domain.PDFAsset{}, err
	}
	if data.Len() > 2<<20 {
		return domain.PDFAsset{}, apperr.ErrBadRequest
	}
	if err = s.pdfStorageQuota(ctx, tx, actor.ID, int64(data.Len())); err != nil {
		return domain.PDFAsset{}, err
	}
	obj, err := s.objects.Put(ctx, bytes.NewReader(data.Bytes()), 2<<20)
	if err != nil {
		return domain.PDFAsset{}, err
	}
	committed := false
	defer func() {
		if !committed {
			s.cleanupPDFObjects(tx, actor.ID, []string{obj.Key})
		}
	}()
	asset, err := catalogJSON[domain.PDFAsset](ctx, tx, `insert into pdf_assets(import_id,kind,page_number,ordinal,object_key,sha256,bytes,width,height)
 values($1,'figure',$2,$3,$4,$5,$6,$7,$8) returning to_jsonb(pdf_assets)-'import_id'-'object_key'-'sha256'`, id, page, ordinal, obj.Key, obj.SHA256, obj.Size, width, height)
	if err != nil {
		return domain.PDFAsset{}, err
	}
	if err = insertAudit(ctx, tx, actor, "pdf.figure_created", "pdf_asset", asset.ID, nil); err != nil {
		return domain.PDFAsset{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return domain.PDFAsset{}, catalogError(err)
	}
	committed = true
	return asset, nil
}

// The author lock resolves uncertain COMMIT outcomes before deleting any unreferenced object.
func (s *Store) cleanupPDFObjects(original pgx.Tx, author string, keys []string) {
	if len(keys) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = original.Rollback(ctx)
	tx, err := s.db.Begin(ctx)
	if err != nil {
		slog.Error("PDF cleanup deferred")
		return
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `select pg_advisory_xact_lock(hashtextextended($1,9))`, author); err != nil {
		slog.Error("PDF cleanup deferred")
		return
	}
	for _, key := range keys {
		if err = s.removeUnreferencedAttachmentObject(ctx, tx, key); err != nil {
			slog.Error("PDF object cleanup failed")
		}
	}
}
func (s *Store) pdfStorageQuota(ctx context.Context, tx pgx.Tx, author string, additional int64) error {
	if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtextextended($1,9))`, author); err != nil {
		return err
	}
	var allowed bool
	err := tx.QueryRow(ctx, `select coalesce((select sum(a.bytes) from pdf_assets a join pdf_imports p on p.id=a.import_id where p.author_id=$1),0)+coalesce((select sum(source_bytes) from pdf_imports where author_id=$1),0)+$2<=536870912`, author, additional).Scan(&allowed)
	if err != nil {
		return err
	}
	if !allowed {
		return apperr.ErrInvalidState
	}
	return nil
}
func (s *Store) ReviewPDFPage(ctx context.Context, actor domain.User, id string, number int, text string) (domain.PDFImport, error) {
	if _, err := s.reviewPDFPage(ctx, actor, id, number, text, ""); err != nil {
		return domain.PDFImport{}, err
	}
	return s.GetPDFImport(ctx, actor, id)
}

func (s *Store) ReviewPDFLessonPage(ctx context.Context, actor domain.User, id, lessonID string, number int, text string) (domain.PDFPageChange, error) {
	if !platform.ValidUUID(lessonID) {
		return domain.PDFPageChange{}, apperr.ErrBadRequest
	}
	return s.reviewPDFPage(ctx, actor, id, number, text, lessonID)
}

func (s *Store) reviewPDFPage(ctx context.Context, actor domain.User, id string, number int, text, lessonID string) (domain.PDFPageChange, error) {
	var result domain.PDFPageChange
	if err := s.checkPDFOwner(ctx, actor, id); err != nil {
		return result, err
	}
	if number < 1 || number > pdfextract.MaxPages || len(text) > 100000 || !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return result, apperr.ErrBadRequest
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return result, err
	}
	defer tx.Rollback(ctx)
	// Use the same course locks as catalog edits and publication before invalidating linked drafts.
	lockedCourses, err := tx.Query(ctx, `select c.id from courses c where c.id in(select l.course_id from learning_lessons l join pdf_lesson_sources src on src.lesson_id=l.id where src.import_id=$1) order by c.id for update`, id)
	if err != nil {
		return result, err
	}
	for lockedCourses.Next() {
	}
	err = lockedCourses.Err()
	lockedCourses.Close()
	if err != nil {
		return result, err
	}
	if lessonID != "" {
		var linked bool
		err = tx.QueryRow(ctx, `select true from pdf_lesson_sources src join learning_lessons l on l.id=src.lesson_id
 where src.import_id=$1 and src.lesson_id=$2 and l.organization_id=$3 and l.author_id=$4`, id, lessonID, actor.OrganizationID, actor.ID).Scan(&linked)
		if err != nil {
			return result, catalogError(err)
		}
	}
	var valid bool
	if err = tx.QueryRow(ctx, `select not ocr_required or length(trim($3))>0 from pdf_pages where import_id=$1 and number=$2 for update`, id, number, text).Scan(&valid); err != nil {
		return result, catalogError(err)
	}
	if !valid {
		return result, apperr.ErrBadRequest
	}
	result.Page, err = catalogJSON[domain.PDFPage](ctx, tx, `update pdf_pages set corrected_text=$3,reviewed_at=now(),reviewed_by=$4
 where import_id=$1 and number=$2 returning to_jsonb(pdf_pages)-'import_id'-'reviewed_by'`, id, number, text, actor.ID)
	if err != nil {
		return result, err
	}
	if _, err = tx.Exec(ctx, `update pdf_lesson_sources set reviewed_revision=null,reviewed_at=null,reviewed_by=null where import_id=$1`, id); err != nil {
		return result, err
	}
	if _, err = tx.Exec(ctx, `update learning_lessons set draft_revision=draft_revision+1,updated_at=now() where id in(select lesson_id from pdf_lesson_sources where import_id=$1)`, id); err != nil {
		return result, err
	}
	if lessonID != "" {
		if err = tx.QueryRow(ctx, `select draft_revision from learning_lessons where id=$1`, lessonID).Scan(&result.Revision); err != nil {
			return result, err
		}
	}
	return result, tx.Commit(ctx)
}

func (s *Store) CreatePDFLesson(ctx context.Context, actor domain.User, id, courseID string, in domain.LearningLessonInput) (domain.LearningLesson, error) {
	if err := validateLearningLesson(&in); err != nil {
		return domain.LearningLesson{}, err
	}
	var lessonID string
	err := s.catalogWrite(ctx, actor, courseID, func(tx pgx.Tx) error {
		source, err := s.getPDF(ctx, tx, actor, id)
		if err != nil {
			return err
		}
		if source.Status != "needs_review" && source.Status != "ocr_required" {
			return apperr.ErrInvalidState
		}
		lessonID, err = insertLearningLesson(ctx, tx, actor, courseID, in)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `insert into pdf_lesson_sources(lesson_id,import_id) values($1,$2)`, lessonID, id)
		return err
	})
	if err != nil {
		return domain.LearningLesson{}, err
	}
	return s.GetLearningLesson(ctx, actor, lessonID)
}
func (s *Store) PDFLessonSource(ctx context.Context, actor domain.User, lessonID string) (map[string]any, error) {
	if _, err := s.learningCourse(ctx, actor, lessonID); err != nil {
		return nil, err
	}
	var id string
	var revision int64
	var reviewed *int64
	err := s.db.QueryRow(ctx, `select p.import_id::text,l.draft_revision,p.reviewed_revision from pdf_lesson_sources p join learning_lessons l on l.id=p.lesson_id where l.id=$1`, lessonID).Scan(&id, &revision, &reviewed)
	if err != nil {
		return nil, catalogError(err)
	}
	source, err := s.GetPDFImport(ctx, actor, id)
	return map[string]any{"source": source, "revision": revision, "reviewed": reviewed != nil && *reviewed == revision}, err
}
func (s *Store) PDFLessonMetadata(ctx context.Context, actor domain.User, lessonID string) (json.RawMessage, error) {
	if err := validatePDFResource(actor, lessonID); err != nil {
		return nil, err
	}
	return catalogJSON[json.RawMessage](ctx, s.db, `select jsonb_build_object(
 'source',`+pdfEditorSourceJSON+`,'revision',l.draft_revision,'reviewed',coalesce(src.reviewed_revision=l.draft_revision,false))
 from pdf_lesson_sources src join learning_lessons l on l.id=src.lesson_id
 join pdf_imports p on p.id=src.import_id
 where l.id=$1 and l.organization_id=$2 and l.author_id=$3 and `+pdfOwner, lessonID, actor.OrganizationID, actor.ID)
}

func (s *Store) ApprovePDFLesson(ctx context.Context, actor domain.User, lessonID string, revision int64, confirmed bool) error {
	if !confirmed {
		return apperr.ErrBadRequest
	}
	courseID, err := s.learningCourse(ctx, actor, lessonID)
	if err != nil {
		return err
	}
	return s.catalogWrite(ctx, actor, courseID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `update pdf_lesson_sources p set reviewed_revision=l.draft_revision,reviewed_at=now(),reviewed_by=$2 from learning_lessons l where l.id=$1 and p.lesson_id=l.id and l.draft_revision=$3
  and exists(select 1 from pdf_pages where import_id=p.import_id) and not exists(select 1 from pdf_pages where import_id=p.import_id and reviewed_at is null)
  and exists(select 1 from exercises e join lesson_versions v on v.id=e.version_id where v.lesson_id=l.id and v.number=0)`, lessonID, actor.ID, revision)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return apperr.ErrInvalidState
		}
		return nil
	})
}

func (s *Store) validatePDFMedia(ctx context.Context, tx pgx.Tx, actor domain.User, media []domain.ExerciseMedia) error {
	if len(media) > 4 {
		return apperr.ErrBadRequest
	}
	seen := map[string]bool{}
	for _, m := range media {
		if !platform.ValidUUID(m.AssetID) || strings.TrimSpace(m.Alt) == "" || len(m.Alt) > 1000 || strings.ContainsRune(m.Alt, 0) || seen[m.AssetID] {
			return apperr.ErrBadRequest
		}
		seen[m.AssetID] = true
		var allowed bool
		err := tx.QueryRow(ctx, `select true from pdf_assets a join pdf_imports p on p.id=a.import_id where a.id=$1 and p.organization_id=$2 and p.author_id=$3 and a.kind='figure'`, m.AssetID, actor.OrganizationID, actor.ID).Scan(&allowed)
		if err != nil {
			return catalogError(err)
		}
	}
	return nil
}
func (s *Store) PDFAsset(ctx context.Context, actor domain.User, id string) (io.ReadCloser, error) {
	if !platform.ValidUUID(id) {
		return nil, apperr.ErrBadRequest
	}
	if s.objects == nil {
		return nil, apperr.ErrInvalidState
	}
	// Never expose source pages to students. A figure must appear in an available version or selected assignment exercise.
	var key, checksum string
	var size int64
	err := s.db.QueryRow(ctx, `select a.object_key,a.bytes,a.sha256 from pdf_assets a join pdf_imports p on p.id=a.import_id where a.id=$4 and p.organization_id=$1 and (
 ($3='tutor' and p.author_id=$2) or (a.kind='figure' and exists(select 1 `+catalogLessonFrom+` join exercises e on e.version_id=v.id where `+catalogLessonAccess+` and v.sealed and e.media @> jsonb_build_array(jsonb_build_object('asset_id',$4::text))))
 or (a.kind='figure' and $3='student' and exists(select 1 `+catalogLessonFrom+` join learning_attempts la on la.lesson_id=l.id and la.student_id=$2 and la.assignment_id is null join exercises e on e.version_id=la.version_id where `+catalogLessonAccess+` and e.media @> jsonb_build_array(jsonb_build_object('asset_id',$4::text))))
 or (a.kind='figure' and exists(select 1 from assignments ass join material_assignments ma on ma.assignment_id=ass.id join exercises e on e.version_id=ma.version_id and e.exercise_key=any(ma.exercise_keys) join relations r on r.tutor_id=ass.tutor_id and r.student_id=ass.student_id and r.organization_id=ass.organization_id and r.status='active'
 where ass.organization_id=$1 and ass.status<>'archived' and (($3='student' and ass.student_id=$2 and ass.status<>'draft') or ($3='tutor' and ass.tutor_id=$2)) and e.media @> jsonb_build_array(jsonb_build_object('asset_id',$4::text))))
 or (a.kind='figure' and exists(select 1 `+studySessionFrom+`join exercises e on e.version_id=la.version_id and e.exercise_key=any(ss.exercise_keys) where `+studySessionAccess+` and e.media @> jsonb_build_array(jsonb_build_object('asset_id',$4::text)))))`, append(catalogArgs(actor), id)...).Scan(&key, &size, &checksum)
	if err != nil {
		return nil, catalogError(err)
	}
	data, err := s.readPDFObject(ctx, key, size, checksum)
	if err != nil {
		return nil, err
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

// Durable leases allow a restart to retry extraction without duplicating derived assets.
func (s *Store) ProcessPDFImport(ctx context.Context) (worked bool, processErr error) {
	if s.pdf == nil || s.objects == nil {
		return false, apperr.ErrInvalidState
	}
	token, err := platform.NewUUID()
	if err != nil {
		return false, err
	}
	var id, key, checksum string
	var size int64
	err = s.db.QueryRow(ctx, `with expired as (
	select id from pdf_imports where status='extracting' and lease_until<now() and extraction_attempts>=3
	order by lease_until,id for update skip locked limit 25
), finalized as (
	update pdf_imports p set status='failed',failure='Обработка прервана. Загрузите документ повторно.',lease_token=null,lease_until=null
	from expired where p.id=expired.id
), job as (select id from pdf_imports where (status='queued' and (lease_until is null or lease_until<now()) or status='extracting' and lease_until<now()) and extraction_attempts<3 order by created_at,id for update skip locked limit 1)
 update pdf_imports p set status='extracting',lease_until=now()+interval '2 minutes',lease_token=$1,extraction_attempts=extraction_attempts+1 from job where p.id=job.id returning p.id::text,p.source_key,p.source_bytes,p.sha256`, token).Scan(&id, &key, &size, &checksum)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	started := time.Now()
	var extractionErr error
	defer func() {
		s.recordBackgroundJob(pdfExtraction, started, errors.Join(processErr, extractionErr))
	}()
	jobCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	source, err := s.readPDFObject(jobCtx, key, size, checksum)
	var result pdfextract.Result
	if err == nil {
		result, err = s.pdf.Extract(jobCtx, source)
	}
	if err != nil {
		extractionErr = err
		if ctx.Err() != nil {
			return true, ctx.Err()
		}
		retryCtx, cancelRetry := context.WithTimeout(ctx, 5*time.Second)
		defer cancelRetry()
		_, writeErr := s.db.Exec(retryCtx, `update pdf_imports set status=case when $3 or extraction_attempts>=3 then 'failed' else 'queued' end,
 failure=case when $3 or extraction_attempts>=3 then 'Не удалось извлечь PDF. Проверьте формат, отсутствие пароля и лимит 10 страниц.' else '' end,
 lease_token=null,lease_until=case when $3 or extraction_attempts>=3 then null
 else now()+make_interval(secs => 15 * power(2, extraction_attempts-1) + 5 * random()) end
 where id=$1 and lease_token=$2`, id, token, errors.Is(err, pdfextract.ErrInvalidPDF))
		return true, writeErr
	}
	tx, err := s.db.Begin(jobCtx)
	if err != nil {
		return true, err
	}
	defer tx.Rollback(jobCtx)
	var locked bool
	if err = tx.QueryRow(jobCtx, `select true from pdf_imports where id=$1 and lease_token=$2 and status='extracting' for update`, id, token).Scan(&locked); err != nil {
		return true, catalogError(err)
	}
	status := "needs_review"
	var author string
	if err = tx.QueryRow(jobCtx, `select author_id::text from pdf_imports where id=$1`, id).Scan(&author); err != nil {
		return true, err
	}
	committed := false
	staged := []string{}
	defer func() {
		if !committed {
			s.cleanupPDFObjects(tx, author, staged)
		}
	}()
	putImage := func(data []byte, kind string, page, ordinal int) (string, error) {
		normalized, e := pdfextract.NormalizePNG(data)
		if e != nil {
			return "", e
		}
		cfg, e := png.DecodeConfig(bytes.NewReader(normalized))
		if e != nil {
			return "", e
		}
		if e = s.pdfStorageQuota(jobCtx, tx, author, int64(len(normalized))); e != nil {
			return "", e
		}
		obj, e := s.objects.Put(jobCtx, bytes.NewReader(normalized), 2<<20)
		if e != nil {
			return "", e
		}
		staged = append(staged, obj.Key)
		var assetID string
		e = tx.QueryRow(jobCtx, `insert into pdf_assets(import_id,kind,page_number,ordinal,object_key,sha256,bytes,width,height) values($1,$2,$3,$4,$5,$6,$7,$8,$9) returning id::text`, id, kind, page, ordinal, obj.Key, obj.SHA256, obj.Size, cfg.Width, cfg.Height).Scan(&assetID)
		return assetID, e
	}
	if len(result.Pages) == 0 || len(result.Pages) > 10 {
		return true, pdfextract.ErrInvalidPDF
	}
	for _, page := range result.Pages {
		assetID, e := putImage(page.PNG, "page", page.Number, 0)
		if e != nil {
			return true, e
		}
		ocr := strings.TrimSpace(page.Text) == ""
		if ocr {
			status = "ocr_required"
		}
		if _, err = tx.Exec(jobCtx, `insert into pdf_pages(import_id,number,original_text,image_id,ocr_required) values($1,$2,$3,$4,$5)`, id, page.Number, page.Text, assetID, ocr); err != nil {
			return true, err
		}
	}
	for _, f := range result.Figures {
		if _, err = putImage(f.PNG, "figure", f.Page, f.Number); err != nil {
			return true, err
		}
	}
	warnings, _ := json.Marshal(result.Warnings)
	if result.Warnings == nil {
		warnings = []byte(`[]`)
	}
	if _, err = tx.Exec(jobCtx, `update pdf_imports set status=$3,warnings=$4,lease_token=null,lease_until=null,
		download_verified=true where id=$1 and lease_token=$2`, id, token, status, warnings); err != nil {
		return true, err
	}
	err = tx.Commit(jobCtx)
	committed = err == nil
	if errors.Is(catalogError(err), apperr.ErrInvalidState) {
		// The source was processed successfully. Keep it available after
		// rolling back its derived assets.
		_, writeErr := s.db.Exec(jobCtx, `update pdf_imports set status='failed',failure=$3,lease_token=null,
			lease_until=null,download_verified=true where id=$1 and lease_token=$2`, id, token, "Недостаточно места для сохранения страниц PDF.")
		extractionErr = err
		return true, writeErr
	}
	return true, err
}
func (s *Store) RunPDFQueue(ctx context.Context, log *slog.Logger) {
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-s.pdfWake:
			timer.Stop()
		}
		for ctx.Err() == nil {
			worked, err := s.ProcessPDFImport(ctx)
			if err != nil && ctx.Err() == nil {
				log.Error("PDF queue processing failed")
			}
			if !worked || err != nil {
				break
			}
		}
		// Pick up remote inserts, expired leases and delayed retries even without a local signal.
		timer.Reset(30 * time.Second)
	}
}
