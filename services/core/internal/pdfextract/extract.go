package pdfextract

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const MaxPDFBytes = 5 << 20
const MaxPages = 10
const MaxResponseBytes = 20 << 20

var ErrInvalidPDF = errors.New("invalid, encrypted, oversized or unsupported PDF")
var encryptedPattern = regexp.MustCompile(`(?mi)^Encrypted:\s+yes`)
var pagesPattern = regexp.MustCompile(`(?m)^Pages:\s+(\d+)\s*$`)

type Page struct {
	Number      int    `json:"number"`
	Text        string `json:"text"`
	PNG         []byte `json:"png"`
	OCRRequired bool   `json:"ocr_required"`
}
type Figure struct {
	Number int    `json:"number"`
	Page   int    `json:"page"`
	PNG    []byte `json:"png"`
}
type Result struct {
	Pages    []Page   `json:"pages"`
	Figures  []Figure `json:"figures"`
	Warnings []string `json:"warnings"`
}
type Runner interface {
	Run(context.Context, string, string, ...string) ([]byte, error)
}
type Commands struct{}

func (Commands) Run(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	if !validPDFToolArguments(dir, name, args) {
		return nil, errors.New("invalid arguments for PDF tool")
	}
	var cmd *exec.Cmd
	switch name {
	case "pdfinfo":
		cmd = exec.CommandContext(ctx, "pdfinfo")
	case "pdfdetach":
		cmd = exec.CommandContext(ctx, "pdfdetach")
	case "pdftotext":
		cmd = exec.CommandContext(ctx, "pdftotext")
	case "pdftoppm":
		cmd = exec.CommandContext(ctx, "pdftoppm")
	case "pdfimages":
		cmd = exec.CommandContext(ctx, "pdfimages")
	default:
		return nil, errors.New("unsupported PDF tool")
	}
	cmd.Args = append(cmd.Args, args...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "LC_ALL=C", "HOME=" + dir, "XDG_CACHE_HOME=" + dir, "TMPDIR=" + dir}
	out := limitedBuffer{limit: 1 << 20}
	stderr := limitedBuffer{limit: 8192}
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("PDF tool %s failed: %w", name, err)
	}
	if (name == "pdfinfo" || name == "pdfdetach") && strings.Contains(stderr.buffer.String(), "Syntax Error:") {
		return nil, ErrInvalidPDF
	}
	return out.buffer.Bytes(), nil
}

// Match only the invocations used by the document pipeline. In particular,
// a request filename, an extra option, or a path outside the worker directory
// cannot supply an argument to Poppler.
func validPDFToolArguments(dir, tool string, args []string) bool {
	input := filepath.Join(dir, "source.pdf")
	match := func(fixed ...string) bool {
		if len(args) != len(fixed) {
			return false
		}
		for i, value := range fixed {
			if value == "{page}" {
				n, err := strconv.Atoi(args[i])
				if err != nil || n < 1 || n > maxAttachmentPages || strconv.Itoa(n) != args[i] {
					return false
				}
			} else if args[i] != value {
				return false
			}
		}
		return true
	}
	switch tool {
	case "pdfinfo":
		return match(input)
	case "pdfdetach":
		return match("-list", input)
	case "pdftotext":
		return match("-f", "1", "-l", "{page}", "-layout", "-enc", "UTF-8", input, "-")
	case "pdftoppm":
		return match("-f", "1", "-l", "{page}", "-forcenum", "-scale-to", "1600", "-png", input, filepath.Join(dir, "page")) ||
			match("-f", "{page}", "-l", "{page}", "-singlefile", "-scale-to", "1600", "-png", input, filepath.Join(dir, "preview"))
	case "pdfimages":
		return match("-list", input) || match("-png", input, filepath.Join(dir, "figure"))
	default:
		return false
	}
}

type limitedBuffer struct {
	buffer bytes.Buffer
	limit  int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if len(p) > b.limit-b.buffer.Len() {
		return 0, errors.New("PDF output limit")
	}
	return b.buffer.Write(p)
}

type Extractor struct{ Runner Runner }

func (e Extractor) Extract(ctx context.Context, source []byte) (Result, error) {
	out := Result{Pages: []Page{}, Figures: []Figure{}, Warnings: []string{"Автоматическое извлечение может содержать ошибки. Сверьте условия, числа и рисунки с оригиналом."}}
	if len(source) > MaxPDFBytes || !bytes.HasPrefix(source, []byte("%PDF-")) {
		return out, ErrInvalidPDF
	}
	root, cleanup, err := stagePDFSource(source)
	if err != nil {
		return out, err
	}
	defer cleanup()
	dir := root.Name()
	input := filepath.Join(dir, "source.pdf")
	runner := e.Runner
	if runner == nil {
		runner = Commands{}
	}
	pages, err := inspectDocument(ctx, runner, dir, input, MaxPages)
	if err != nil {
		return out, err
	}
	lastPage := strconv.Itoa(pages)
	text, err := runner.Run(ctx, dir, "pdftotext", "-f", "1", "-l", lastPage, "-layout", "-enc", "UTF-8", input, "-")
	if err != nil {
		return out, ErrInvalidPDF
	}
	pageTexts := bytes.SplitN(text, []byte{'\f'}, pages+1)
	if len(pageTexts) != pages+1 || len(pageTexts[pages]) != 0 {
		return out, ErrInvalidPDF
	}
	for _, page := range pageTexts[:pages] {
		if len(page)+1 > 100000 {
			return out, ErrInvalidPDF
		}
	}

	prefix := filepath.Join(dir, "page")
	if _, err = runner.Run(ctx, dir, "pdftoppm", "-f", "1", "-l", lastPage, "-forcenum", "-scale-to", "1600", "-png", input, prefix); err != nil {
		return out, ErrInvalidPDF
	}
	total := 0
	for number := 1; number <= pages; number++ {
		name := fmt.Sprintf("page-%0*d.png", len(lastPage), number)
		image, err := readPNG(root, name)
		if err != nil {
			return out, err
		}
		_ = root.Remove(name)
		total += len(image)
		if total > 12<<20 {
			return out, ErrInvalidPDF
		}
		text := string(pageTexts[number-1])
		out.Pages = append(out.Pages, Page{Number: number, Text: text + "\f", PNG: image, OCRRequired: strings.TrimSpace(text) == ""})
	}
	list, err := runner.Run(ctx, dir, "pdfimages", "-list", input)
	if err != nil {
		return out, ErrInvalidPDF
	}
	imagePages := map[int]int{}
	for _, line := range strings.Split(string(list), "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		page, pe := strconv.Atoi(f[0])
		index, ie := strconv.Atoi(f[1])
		if pe == nil && ie == nil && page >= 1 && page <= pages {
			imagePages[index] = page
		}
	}
	if len(imagePages) > 20 {
		out.Warnings = append(out.Warnings, "В PDF более 20 изображений. Для рисунков доступны полные изображения страниц.")
		return out, nil
	}
	if len(imagePages) > 0 {
		prefix := filepath.Join(dir, "figure")
		if _, err = runner.Run(ctx, dir, "pdfimages", "-png", input, prefix); err != nil {
			return out, ErrInvalidPDF
		}
		files, err := filepath.Glob(prefix + "-*.png")
		if err != nil {
			return out, err
		}
		sort.Strings(files)
		for _, file := range files {
			index, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(filepath.Base(file), "figure-"), ".png"))
			if err != nil {
				continue
			}
			page := imagePages[index]
			if page == 0 {
				continue
			}
			image, err := readPNG(root, filepath.Base(file))
			if err != nil {
				out.Warnings = append(out.Warnings, "Некоторые встроенные рисунки слишком велики; используйте изображение страницы.")
				continue
			}
			if total+len(image) > 12<<20 {
				out.Warnings = append(out.Warnings, "Достигнут лимит рисунков; используйте изображения страниц.")
				break
			}
			total += len(image)
			out.Figures = append(out.Figures, Figure{Number: index, Page: page, PNG: image})
		}
	}
	return out, nil
}
func readBounded(root *os.Root, path string, limit int64) ([]byte, error) {
	f, err := root.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, ErrInvalidPDF
	}
	return data, nil
}
func readPNG(root *os.Root, path string) ([]byte, error) {
	data, err := readBounded(root, path, 2<<20)
	if err != nil {
		return nil, err
	}
	image, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || image.Width < 1 || image.Height < 1 || image.Width > 3000 || image.Height > 3000 || image.Width*image.Height > 4_000_000 {
		return nil, ErrInvalidPDF
	}
	return data, nil
}
