package loader

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestLoad_SingleDocument(t *testing.T) {
	docs, err := Load("testdata/single.yaml")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(docs) != 1 {
		t.Fatalf("expected 1 document, got %d", len(docs))
	}
}

func TestLoad_MultiDocument(t *testing.T) {
	docs, err := Load("testdata/multi.yaml")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(docs) != 2 {
		t.Fatalf("expected 2 documents, got %d", len(docs))
	}
}

func TestLoad_FileNotFound(t *testing.T) {
	_, err := Load("testdata/does-not-exist.yaml")
	if err == nil {
		t.Fatal("expected error for missing file, got nil")
	}
}

func TestLoad_EmptyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty.yaml")
	if err := os.WriteFile(path, []byte{}, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Load(path)
	if err == nil {
		t.Fatal("expected error for empty file, got nil")
	}
}

func TestSplitDocuments_LeadingSeparator(t *testing.T) {
	input := []byte("---\nkind: Deployment\n")
	docs := splitDocuments(input)
	if len(docs) != 1 {
		t.Fatalf("expected 1 document after leading ---, got %d", len(docs))
	}
}

func TestSplitDocuments_ConsecutiveSeparators(t *testing.T) {
	// Consecutive --- produce empty documents that must be dropped.
	input := []byte("---\n---\nkind: Deployment\n---\n---\n")
	docs := splitDocuments(input)
	if len(docs) != 1 {
		t.Fatalf("expected 1 document, got %d", len(docs))
	}
}

func TestSplitDocuments_TrailingSeparator(t *testing.T) {
	input := []byte("kind: Deployment\n---\n")
	docs := splitDocuments(input)
	if len(docs) != 1 {
		t.Fatalf("expected 1 document before trailing ---, got %d", len(docs))
	}
}

func TestSplitDocuments_SeparatorWithTrailingSpace(t *testing.T) {
	input := []byte("kind: A\n---   \nkind: B\n")
	docs := splitDocuments(input)
	if len(docs) != 2 {
		t.Fatalf("expected 2 documents, got %d", len(docs))
	}
}

func TestSplitDocuments_Empty(t *testing.T) {
	if docs := splitDocuments([]byte{}); len(docs) != 0 {
		t.Fatalf("expected 0 documents for empty input, got %d", len(docs))
	}
}

func TestSplitDocuments_LongLine(t *testing.T) {
	longValue := bytes.Repeat([]byte("x"), 128*1024) // 128 KiB — double the scanner default
	doc := append([]byte("data: "), longValue...)
	docs := splitDocuments(doc)
	if len(docs) != 1 {
		t.Fatalf("expected 1 document, got %d", len(docs))
	}
	if !bytes.Contains(docs[0], longValue) {
		t.Errorf("long line was truncated: got %d bytes, want at least %d", len(docs[0]), len(longValue))
	}
}
