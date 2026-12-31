package pdfextract

import (
	"context"
	"path/filepath"
	"strconv"
)

func (e Extractor) RenderPage(ctx context.Context, source []byte, page int) ([]byte, int, error) {
	if !validPDFEnvelope(source) || page < 1 || page > maxAttachmentPages {
		return nil, 0, ErrInvalidPDF
	}
	root, cleanup, err := stagePDFSource(source)
	if err != nil {
		return nil, 0, err
	}
	defer cleanup()
	runner := e.Runner
	if runner == nil {
		runner = Commands{}
	}
	dir := root.Name()
	input := filepath.Join(dir, "source.pdf")
	pages, err := inspectDocument(ctx, runner, dir, input, maxAttachmentPages)
	if err != nil {
		return nil, 0, err
	}
	if page > pages {
		return nil, pages, ErrInvalidPDF
	}
	number := strconv.Itoa(page)
	if _, err = runner.Run(ctx, dir, "pdftoppm", "-f", number, "-l", number, "-singlefile", "-scale-to", "1600", "-png",
		input, filepath.Join(dir, "preview")); err != nil {
		return nil, pages, err
	}
	image, err := readPNG(root, "preview.png")
	return image, pages, err
}
