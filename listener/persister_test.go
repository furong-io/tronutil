package listener

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func newTestFilePersister(t *testing.T) (*FilePersister, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "next_height")
	p := NewFilePersister(&FilePersisterOptions{Path: path}).(*FilePersister)
	return p, path
}

func TestFilePersister_LoadNextHeight_FileNotExist(t *testing.T) {
	p, _ := newTestFilePersister(t)

	height, exists, err := p.LoadNextHeight(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if exists {
		t.Fatalf("expected exists=false, got true (height=%d)", height)
	}
}

func TestFilePersister_LoadNextHeight_EmptyOrBlankFile(t *testing.T) {
	tests := []struct {
		name    string
		content string
	}{
		{"空文件", ""},
		{"仅包含空白字符", "   \n\t  "},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, path := newTestFilePersister(t)
			if err := os.WriteFile(path, []byte(tt.content), 0o600); err != nil {
				t.Fatalf("write test file: %v", err)
			}

			height, exists, err := p.LoadNextHeight(context.Background())
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if exists {
				t.Fatalf("expected exists=false, got true (height=%d)", height)
			}
		})
	}
}

func TestFilePersister_LoadNextHeight_ValidContent(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    int64
	}{
		{"普通正数", "12345", 12345},
		{"零值", "0", 0},
		{"负数", "-1", -1},
		{"带尾随换行", "12345\n", 12345},
		{"带首尾空白", "  12345  ", 12345},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, path := newTestFilePersister(t)
			if err := os.WriteFile(path, []byte(tt.content), 0o600); err != nil {
				t.Fatalf("write test file: %v", err)
			}

			height, exists, err := p.LoadNextHeight(context.Background())
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !exists {
				t.Fatalf("expected exists=true, got false")
			}
			if height != tt.want {
				t.Fatalf("height = %d, want %d", height, tt.want)
			}
		})
	}
}

func TestFilePersister_LoadNextHeight_InvalidContent(t *testing.T) {
	p, path := newTestFilePersister(t)
	if err := os.WriteFile(path, []byte("not-a-number"), 0o600); err != nil {
		t.Fatalf("write test file: %v", err)
	}

	_, _, err := p.LoadNextHeight(context.Background())
	if err == nil {
		t.Fatalf("expected error for invalid content, got nil")
	}
}

func TestFilePersister_SaveNextHeight_RoundTrip(t *testing.T) {
	p, _ := newTestFilePersister(t)
	ctx := context.Background()

	heights := []int64{0, 1, 42, 9_999_999_999, -1}
	for _, h := range heights {
		if err := p.SaveNextHeight(ctx, h); err != nil {
			t.Fatalf("SaveNextHeight(%d) error: %v", h, err)
		}

		got, exists, err := p.LoadNextHeight(ctx)
		if err != nil {
			t.Fatalf("LoadNextHeight error: %v", err)
		}
		if !exists {
			t.Fatalf("expected exists=true after save")
		}
		if got != h {
			t.Fatalf("LoadNextHeight() = %d, want %d", got, h)
		}
	}
}

func TestFilePersister_SaveNextHeight_OverwritesExistingContent(t *testing.T) {
	p, path := newTestFilePersister(t)
	ctx := context.Background()

	if err := os.WriteFile(path, []byte("100"), 0o600); err != nil {
		t.Fatalf("write initial file: %v", err)
	}

	if err := p.SaveNextHeight(ctx, 200); err != nil {
		t.Fatalf("SaveNextHeight error: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read file: %v", err)
	}
	if string(data) != "200" {
		t.Fatalf("file content = %q, want %q", string(data), "200")
	}
}

func TestFilePersister_SaveNextHeight_NoLeftoverTempFile(t *testing.T) {
	p, path := newTestFilePersister(t)
	dir := filepath.Dir(path)

	if err := p.SaveNextHeight(context.Background(), 1); err != nil {
		t.Fatalf("SaveNextHeight error: %v", err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != filepath.Base(path) {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("expected only target file in dir, got %v", names)
	}
}

func TestFilePersister_SaveNextHeight_DirNotExist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing-dir", "next_height")
	p := NewFilePersister(&FilePersisterOptions{Path: path})

	if err := p.SaveNextHeight(context.Background(), 1); err == nil {
		t.Fatalf("expected error when parent dir does not exist, got nil")
	}
}
