package pdfextract

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type Client struct {
	origin string
	http   *http.Client
}

func NewClient(base string) (*Client, error) {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" || u.Path != "" && u.Path != "/" {
		return nil, errors.New("invalid PDF extractor endpoint")
	}
	u.Path = ""
	u.RawPath = ""
	return &Client{origin: u.String(), http: &http.Client{Timeout: 45 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

func (c *Client) Validate(ctx context.Context, source []byte) error {
	if !validPDFEnvelope(source) {
		return ErrInvalidPDF
	}
	response, err := c.request(ctx, "/validate", source)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusNoContent:
		return nil
	case http.StatusRequestEntityTooLarge, http.StatusUnprocessableEntity:
		return ErrInvalidPDF
	default:
		return errors.New("PDF validation service unavailable")
	}
}

func (c *Client) RenderPage(ctx context.Context, source []byte, page int) ([]byte, int, error) {
	if !validPDFEnvelope(source) || page < 1 || page > maxAttachmentPages {
		return nil, 0, ErrInvalidPDF
	}
	response, err := c.request(ctx, "/page?page="+strconv.Itoa(page), source)
	if err != nil {
		return nil, 0, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusUnprocessableEntity {
		return nil, 0, ErrInvalidPDF
	}
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "image/png" {
		return nil, 0, errors.New("PDF preview service unavailable")
	}
	pages, err := strconv.Atoi(response.Header.Get("X-PDF-Pages"))
	if err != nil || pages < page || pages > maxAttachmentPages {
		return nil, 0, ErrInvalidPDF
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, (2<<20)+1))
	if err != nil {
		return nil, 0, err
	}
	png, err := NormalizePNG(raw)
	return png, pages, err
}

func (c *Client) Extract(ctx context.Context, source []byte) (Result, error) {
	var out Result
	if len(source) > MaxPDFBytes || !bytes.HasPrefix(source, []byte("%PDF-")) {
		return out, ErrInvalidPDF
	}
	response, err := c.request(ctx, "/extract", source)
	if err != nil {
		return out, err
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		if response.StatusCode == 422 || response.StatusCode == 413 {
			return out, ErrInvalidPDF
		}
		return out, errors.New("PDF extraction service did not complete the document")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, MaxResponseBytes+1))
	if err != nil {
		return out, err
	}
	if len(data) > MaxResponseBytes {
		return out, ErrInvalidPDF
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&out); err != nil {
		return out, err
	}
	if err = decoder.Decode(new(any)); err != io.EOF {
		return out, ErrInvalidPDF
	}
	if len(out.Pages) < 1 || len(out.Pages) > MaxPages || len(out.Figures) > 20 || len(out.Warnings) > 25 {
		return out, ErrInvalidPDF
	}
	for i := range out.Pages {
		p := &out.Pages[i]
		if p.Number != i+1 || len(p.Text) > 100000 || !utf8.ValidString(p.Text) || strings.ContainsRune(p.Text, 0) {
			return out, ErrInvalidPDF
		}
		p.OCRRequired = strings.TrimSpace(p.Text) == ""
		p.PNG, err = NormalizePNG(p.PNG)
		if err != nil {
			return out, err
		}
	}
	for i := range out.Figures {
		f := &out.Figures[i]
		if f.Page < 1 || f.Page > len(out.Pages) || f.Number < 0 {
			return out, ErrInvalidPDF
		}
		f.PNG, err = NormalizePNG(f.PNG)
		if err != nil {
			return out, err
		}
	}
	for _, warning := range out.Warnings {
		if len(warning) > 2000 || !utf8.ValidString(warning) {
			return out, ErrInvalidPDF
		}
	}
	return out, nil
}

func (c *Client) request(ctx context.Context, path string, source []byte) (*http.Response, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, c.origin+path, bytes.NewReader(source))
	if err != nil {
		return nil, err
	}
	r.Header.Set("Content-Type", "application/pdf")
	return c.http.Do(r) // #nosec G704 -- Origin is operator-configured and callers supply fixed worker paths. Redirects are disabled.
}

// Re-encoding strips ancillary content before a derived image reaches the application origin.
func NormalizePNG(data []byte) ([]byte, error) {
	if len(data) > 2<<20 {
		return nil, ErrInvalidPDF
	}
	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width < 1 || config.Height < 1 || config.Width > 3000 || config.Height > 3000 || config.Width*config.Height > 4_000_000 {
		return nil, ErrInvalidPDF
	}
	image, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrInvalidPDF
	}
	var out bytes.Buffer
	if err = png.Encode(&out, image); err != nil {
		return nil, err
	}
	if out.Len() > 2<<20 {
		return nil, ErrInvalidPDF
	}
	return out.Bytes(), nil
}
