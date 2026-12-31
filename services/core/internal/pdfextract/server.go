package pdfextract

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"
)

func Handler(extractor Extractor) http.Handler {
	busy := make(chan struct{}, 1)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Method == http.MethodGet && r.URL.Path == "/healthz" {
			w.WriteHeader(http.StatusOK)
			return
		}
		if r.Method != http.MethodPost || r.URL.Path != "/extract" && r.URL.Path != "/validate" && r.URL.Path != "/page" {
			http.NotFound(w, r)
			return
		}
		kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || kind != "application/pdf" {
			http.Error(w, "PDF content type required", http.StatusUnsupportedMediaType)
			return
		}
		select {
		case busy <- struct{}{}:
			defer func() { <-busy }()
		default:
			http.Error(w, "extractor busy", http.StatusTooManyRequests)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
		defer cancel()
		source, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxPDFBytes))
		if err != nil {
			http.Error(w, "PDF size limit exceeded", http.StatusRequestEntityTooLarge)
			return
		}
		if r.URL.Path == "/page" {
			page, _ := strconv.Atoi(r.URL.Query().Get("page"))
			png, pages, err := extractor.RenderPage(ctx, source, page)
			if err != nil {
				status := http.StatusServiceUnavailable
				if errors.Is(err, ErrInvalidPDF) {
					status = http.StatusUnprocessableEntity
				}
				http.Error(w, "PDF page unavailable", status)
				return
			}
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("X-PDF-Pages", strconv.Itoa(pages))
			_, _ = w.Write(png)
			return
		}
		if r.URL.Path == "/validate" {
			if err = extractor.Validate(ctx, source); err != nil {
				status := http.StatusServiceUnavailable
				if errors.Is(err, ErrInvalidPDF) {
					status = http.StatusUnprocessableEntity
				}
				http.Error(w, "PDF validation failed", status)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		result, err := extractor.Extract(ctx, source)
		if err != nil {
			status := http.StatusServiceUnavailable
			if errors.Is(err, ErrInvalidPDF) {
				status = http.StatusUnprocessableEntity
			}
			http.Error(w, "PDF extraction failed, check format, encryption and page limits", status)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(result)
	})
}
