//go:build unix

package mailcssinliner_test

import (
	"errors"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/bowerbird-si/laravel-go-mail-css-inliner"
)

func TestRejectsFIFOAsCSSFiles(t *testing.T) {
	dir := t.TempDir()
	fifoPath := filepath.Join(dir, "pipe.css")
	if err := syscall.Mkfifo(fifoPath, 0o600); err != nil {
		t.Fatalf("mkfifo: %v", err)
	}

	_, err := mailcssinliner.New(mailcssinliner.WithCSSFile(fifoPath))
	if !errors.Is(err, mailcssinliner.ErrInvalidConfigPath) {
		t.Fatalf("FIFO as configured CSS file: expected ErrInvalidConfigPath, got %v", err)
	}

	linkInliner, err := mailcssinliner.New(mailcssinliner.WithAllowedLinkDir(dir))
	if err != nil {
		t.Fatalf("New allowed dir: %v", err)
	}
	defer func() { _ = linkInliner.Close() }()

	_, err = linkInliner.Inline(`<html><head><link rel="stylesheet" href="pipe.css"></head><body><p>Hi</p></body></html>`)
	if !errors.Is(err, mailcssinliner.ErrDisallowedStylesheetPath) {
		t.Fatalf("FIFO as linked CSS file: expected ErrDisallowedStylesheetPath, got %v", err)
	}
}
