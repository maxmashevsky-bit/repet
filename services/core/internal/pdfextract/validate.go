package pdfextract

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
)

const maxAttachmentPages = 100

var javascriptPattern = regexp.MustCompile(`(?mi)^JavaScript:\s+yes\s*$`)
var embeddedCountPattern = regexp.MustCompile(`(?mi)^0 embedded files\s*$`)

func validPDFEnvelope(source []byte) bool {
	return len(source) <= MaxPDFBytes && bytes.HasPrefix(source, []byte("%PDF-")) &&
		bytes.HasSuffix(bytes.TrimSpace(source), []byte("%%EOF"))
}

func inspectPDFInfo(info []byte, maximumPages int) (int, error) {
	match := pagesPattern.FindSubmatch(info)
	if len(match) != 2 || encryptedPattern.Match(info) || javascriptPattern.Match(info) {
		return 0, ErrInvalidPDF
	}
	pages, _ := strconv.Atoi(string(match[1]))
	if pages < 1 || pages > maximumPages {
		return 0, ErrInvalidPDF
	}
	return pages, nil
}

// Validate inspects an attachment in the private PDF worker using Poppler.
func (e Extractor) Validate(ctx context.Context, source []byte) error {
	if !validPDFEnvelope(source) {
		return ErrInvalidPDF
	}
	root, cleanup, err := stagePDFSource(source)
	if err != nil {
		return err
	}
	defer cleanup()
	runner := e.Runner
	if runner == nil {
		runner = Commands{}
	}
	dir := root.Name()
	_, err = inspectDocument(ctx, runner, dir, filepath.Join(dir, "source.pdf"), maxAttachmentPages)
	return err
}

func stagePDFSource(source []byte) (*os.Root, func(), error) {
	dir, err := os.MkdirTemp("", "repet-pdf-check-")
	if err != nil {
		return nil, nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		_ = os.RemoveAll(dir)
		return nil, nil, err
	}
	cleanup := func() {
		_ = root.Close()
		_ = os.RemoveAll(dir)
	}
	if err = root.WriteFile("source.pdf", source, 0600); err != nil {
		cleanup()
		return nil, nil, err
	}
	return root, cleanup, nil
}

func inspectDocument(ctx context.Context, runner Runner, dir, input string, maximumPages int) (int, error) {
	info, err := runner.Run(ctx, dir, "pdfinfo", input)
	if err != nil {
		return 0, inspectionError(ctx, err)
	}
	pages, err := inspectPDFInfo(info, maximumPages)
	if err != nil {
		return 0, err
	}
	files, err := runner.Run(ctx, dir, "pdfdetach", "-list", input)
	if err != nil {
		return 0, inspectionError(ctx, err)
	}
	if !embeddedCountPattern.Match(files) {
		return 0, ErrInvalidPDF
	}
	return pages, nil
}

func inspectionError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
		return err
	}
	return ErrInvalidPDF
}
