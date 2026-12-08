package main

import (
	"log"
	"net/http"
	"os"
	"os/exec"
	"time"
	"tutor-platform/services/core/internal/pdfextract"
)

func main() {
	for _, tool := range []string{"pdfinfo", "pdfdetach", "pdftotext", "pdftoppm", "pdfimages"} {
		if _, err := exec.LookPath(tool); err != nil {
			log.Fatal("missing PDF tool: ", tool)
		}
	}
	address := os.Getenv("PDF_WORKER_ADDR")
	if address == "" {
		address = ":8092"
	}
	server := &http.Server{Addr: address, Handler: pdfextract.Handler(pdfextract.Extractor{}), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 45 * time.Second, IdleTimeout: 30 * time.Second}
	log.Fatal(server.ListenAndServe())
}
