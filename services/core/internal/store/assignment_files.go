package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/chatfiles"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/pdfextract"
	"tutor-platform/services/core/internal/platform"
)

const AssignmentFilesMaxBytes = 5 << 20
const AssignmentFilesMaxCount = 5

type AssignmentFileInput struct {
	Filename string
	Data     []byte
}

type assignmentPDFValidator interface {
	Validate(context.Context, []byte) error
}

func (s *Store) prepareAssignmentFiles(ctx context.Context, files []AssignmentFileInput) ([]AssignmentFileInput, []domain.AssignmentFile, error) {
	if len(files) > AssignmentFilesMaxCount {
		return nil, nil, apperr.ErrBadRequest
	}
	if len(files) == 0 {
		return nil, nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	normalized := make([]AssignmentFileInput, 0, len(files))
	metadata := make([]domain.AssignmentFile, 0, len(files))
	var inputBytes, storedBytes int
	for _, file := range files {
		name := strings.TrimSpace(file.Filename)
		inputBytes += len(file.Data)
		if len(file.Data) == 0 || inputBytes > AssignmentFilesMaxBytes || name == "" || !utf8.ValidString(name) ||
			utf8.RuneCountInString(name) > 120 || strings.ContainsAny(name, "/\\") ||
			strings.ContainsFunc(name, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) {
			return nil, nil, apperr.ErrBadRequest
		}
		var contentType string
		data := file.Data
		switch strings.ToLower(path.Ext(name)) {
		case ".pdf":
			if !bytes.HasPrefix(data, []byte("%PDF-")) || !bytes.HasSuffix(bytes.TrimSpace(data), []byte("%%EOF")) {
				return nil, nil, apperr.ErrBadRequest
			}
			validator, ok := s.pdf.(assignmentPDFValidator)
			if !ok {
				return nil, nil, apperr.ErrAttachmentValidationUnavailable
			}
			if err := validator.Validate(ctx, data); err != nil {
				if errors.Is(err, pdfextract.ErrInvalidPDF) {
					return nil, nil, apperr.ErrBadRequest
				}
				return nil, nil, apperr.ErrAttachmentValidationUnavailable
			}
			contentType = "application/pdf"
		case ".jpg", ".jpeg", ".png":
			content, err := chatfiles.NormalizeImage(name, data, AssignmentFilesMaxBytes)
			if err != nil {
				return nil, nil, apperr.ErrBadRequest
			}
			contentType, data = content.Type, content.Bytes
		default:
			return nil, nil, apperr.ErrBadRequest
		}
		storedBytes += len(data)
		if storedBytes > AssignmentFilesMaxBytes {
			return nil, nil, apperr.ErrBadRequest
		}
		hash := sha256.Sum256(data)
		normalized = append(normalized, AssignmentFileInput{Filename: name, Data: data})
		fileMetadata := domain.AssignmentFile{Filename: name, ContentType: contentType, Size: len(data), SHA256: hex.EncodeToString(hash[:])}
		if !bytes.Equal(data, file.Data) {
			sourceHash := sha256.Sum256(file.Data)
			fileMetadata.SourceSHA256 = hex.EncodeToString(sourceHash[:])
		}
		metadata = append(metadata, fileMetadata)
	}
	return normalized, metadata, nil
}

func insertAssignmentFiles(ctx context.Context, tx pgx.Tx, id, purpose string, files []AssignmentFileInput, metadata []domain.AssignmentFile) error {
	var batch pgx.Batch
	for i, file := range metadata {
		batch.Queue(`insert into assignment_files(assignment_id,purpose,position,filename,content_type,size_bytes,sha256,data,source_sha256)
			values($1,$2,$3,$4,$5,$6,$7,$8,case when $2='submission' then nullif($9,'') end)`,
			id, purpose, i, file.Filename, file.ContentType, file.Size, file.SHA256, files[i].Data, file.SourceSHA256)
	}
	if batch.Len() == 0 {
		return nil
	}
	return tx.SendBatch(ctx, &batch).Close()
}

const assignmentFilesAccess = `a.kind='text' and a.status<>'archived' and a.organization_id=$2
	and (($3='tutor' and a.tutor_id=$4) or ($3='student' and a.student_id=$4 and ` + assignmentVisibleToStudent + `))
	and exists(select 1 from relations r where r.organization_id=a.organization_id and r.tutor_id=a.tutor_id
		and r.student_id=a.student_id and r.status='active')`

// Project metadata in the same snapshot as the submission revision. File bytes are fetched on demand.
const assignmentFilesJSON = `case when ` + assignmentFilesAccess + ` then (
	select jsonb_agg(jsonb_strip_nulls(jsonb_build_object('id', f.id, 'filename', f.filename, 'content_type', f.content_type,
		'size', f.size_bytes, 'sha256', f.sha256, 'purpose', f.purpose,
		'source_sha256', case when f.owner_id=$4 then f.source_sha256 end)) order by f.purpose, f.position)
	from assignment_files f where f.assignment_id=a.id
) end`

func (s *Store) DownloadAssignmentFile(ctx context.Context, actor domain.User, assignmentID, fileID string) (domain.AssignmentFile, []byte, error) {
	if !platform.ValidUUID(assignmentID) || !platform.ValidUUID(fileID) {
		return domain.AssignmentFile{}, nil, apperr.ErrBadRequest
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return domain.AssignmentFile{}, nil, err
	}
	defer tx.Rollback(ctx)
	var file domain.AssignmentFile
	var data []byte
	err = tx.QueryRow(ctx, `select f.filename,f.content_type,f.data
		from assignments a join assignment_files f on f.assignment_id=a.id
		where a.id=$1 and `+assignmentFilesAccess+` and f.id=$5`,
		assignmentID, actor.OrganizationID, string(actor.Role), actor.ID, fileID).Scan(&file.Filename, &file.ContentType, &data)
	if err != nil {
		return domain.AssignmentFile{}, nil, catalogError(err)
	}
	if err = insertAudit(ctx, tx, actor, "assignment_file.downloaded", "assignment_file", fileID, nil); err != nil {
		return domain.AssignmentFile{}, nil, err
	}
	return file, data, tx.Commit(ctx)
}

func (s *Store) RenderHomeworkPDF(ctx context.Context, data []byte, page int) ([]byte, int, error) {
	renderer, ok := s.pdf.(interface {
		RenderPage(context.Context, []byte, int) ([]byte, int, error)
	})
	if !ok {
		return nil, 0, apperr.ErrAttachmentValidationUnavailable
	}
	image, pages, err := renderer.RenderPage(ctx, data, page)
	if errors.Is(err, pdfextract.ErrInvalidPDF) {
		return nil, 0, apperr.ErrBadRequest
	}
	if err != nil {
		return nil, 0, apperr.ErrAttachmentValidationUnavailable
	}
	return image, pages, nil
}
