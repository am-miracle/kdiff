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

// directory loading

func writeYAML(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLoad_Directory_LoadsAllYAMLFiles(t *testing.T) {
	dir := t.TempDir()
	writeYAML(t, dir, "a.yaml", "kind: ConfigMap\nmetadata:\n  name: a\n")
	writeYAML(t, dir, "b.yaml", "kind: ConfigMap\nmetadata:\n  name: b\n")

	docs, err := Load(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(docs) != 2 {
		t.Fatalf("expected 2 documents, got %d", len(docs))
	}
}

func TestLoad_Directory_YMLExtension(t *testing.T) {
	dir := t.TempDir()
	writeYAML(t, dir, "a.yml", "kind: ConfigMap\nmetadata:\n  name: a\n")

	docs, err := Load(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(docs) != 1 {
		t.Fatalf("expected 1 document from .yml file, got %d", len(docs))
	}
}

func TestLoad_Directory_IgnoresNonYAML(t *testing.T) {
	dir := t.TempDir()
	writeYAML(t, dir, "a.yaml", "kind: ConfigMap\nmetadata:\n  name: a\n")
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("ignore me"), 0o600); err != nil {
		t.Fatal(err)
	}

	docs, err := Load(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(docs) != 1 {
		t.Fatalf("expected 1 document (ignoring .txt), got %d", len(docs))
	}
}

func TestLoad_Directory_EmptyReturnsError(t *testing.T) {
	_, err := Load(t.TempDir())
	if err == nil {
		t.Fatal("expected error for directory with no YAML files, got nil")
	}
}

func TestLoad_Directory_AlphabeticalOrder(t *testing.T) {
	dir := t.TempDir()
	writeYAML(t, dir, "z.yaml", "kind: ConfigMap\nmetadata:\n  name: z\n")
	writeYAML(t, dir, "a.yaml", "kind: ConfigMap\nmetadata:\n  name: a\n")

	docs, err := Load(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(docs) != 2 {
		t.Fatalf("expected 2 documents, got %d", len(docs))
	}
	if !bytes.Contains(docs[0], []byte("name: a")) {
		t.Errorf("expected first document from a.yaml (alphabetical), got: %s", docs[0])
	}
}

func TestLoad_Directory_MultiDocFile(t *testing.T) {
	dir := t.TempDir()
	writeYAML(t, dir, "multi.yaml", "kind: ConfigMap\nmetadata:\n  name: a\n---\nkind: ConfigMap\nmetadata:\n  name: b\n")

	docs, err := Load(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(docs) != 2 {
		t.Fatalf("expected 2 documents from multi-doc file in directory, got %d", len(docs))
	}
}

// ---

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
