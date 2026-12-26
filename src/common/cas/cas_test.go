package cas

import (
	"bytes"
	"mime/multipart"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

type memFile struct {
	*bytes.Reader
}

func (memFile) Close() error { return nil }

func TestPublicExtensionAllowList(t *testing.T) {
	htmlContent := []byte("<html><script>alert(1)</script></html>")
	f := &CASFile{
		Content:    memFile{bytes.NewReader(htmlContent)},
		Header:     &multipart.FileHeader{Filename: "evil.html"},
		Visibility: VisibilityPublic,
	}
	ext := f.getExtension()
	if ext != ".bin" {
		t.Fatalf("expected HTML upload in public storage to get .bin extension, got %q", ext)
	}
}

func TestSaveAndDeleteFromDisk(t *testing.T) {
	origDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	if err := os.Chdir(tmp); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origDir) })

	payload := []byte("hello lunaspire cas")
	f := &CASFile{
		Content:    memFile{bytes.NewReader(payload)},
		Header:     &multipart.FileHeader{Filename: "hello.txt"},
		Visibility: VisibilityPrivate,
	}

	savedPath, _, written, err := f.SaveToDisk()
	if err != nil {
		t.Fatalf("SaveToDisk failed: %v", err)
	}
	if written != int64(len(payload)) {
		t.Fatalf("written=%d, want %d", written, len(payload))
	}
	if !strings.HasPrefix(savedPath, "storage/") {
		t.Fatalf("unexpected path %q", savedPath)
	}
	if err := DeleteFromDisk(filepath.FromSlash(savedPath)); err != nil {
		t.Fatalf("DeleteFromDisk failed: %v", err)
	}
	if _, err := os.Stat(savedPath); !os.IsNotExist(err) {
		t.Fatalf("expected file to be deleted, stat err=%v", err)
	}
}

func TestConcurrentSaveAndDelete(t *testing.T) {
	origDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	if err := os.Chdir(tmp); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origDir) })

	payload := []byte("concurrent cas test payload")
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			f := &CASFile{
				Content:    memFile{bytes.NewReader(payload)},
				Header:     &multipart.FileHeader{Filename: "test.txt"},
				Visibility: VisibilityPrivate,
			}
			p, _, _, err := f.SaveToDisk()
			if err != nil {
				t.Errorf("SaveToDisk error: %v", err)
				return
			}
			if err := DeleteFromDisk(filepath.FromSlash(p)); err != nil {
				t.Errorf("DeleteFromDisk error: %v", err)
			}
		}()
	}
	wg.Wait()
}
