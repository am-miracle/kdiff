package parser

import (
	"strings"
	"testing"

	"github.com/am-miracle/kdiff/internal/loader"
)

func TestParse_ValidDeployment(t *testing.T) {
	docs, err := loader.Load("testdata/deployment.yaml")
	if err != nil {
		t.Fatalf("loader: %v", err)
	}
	resources, err := Parse(docs)
	if err != nil {
		t.Fatalf("unexpected parse error: %v", err)
	}
	if len(resources) != 1 {
		t.Fatalf("expected 1 resource, got %d", len(resources))
	}

	r := resources[0]
	if r.Kind != "Deployment" {
		t.Errorf("Kind: got %q, want %q", r.Kind, "Deployment")
	}
	if r.Name != "api" {
		t.Errorf("Name: got %q, want %q", r.Name, "api")
	}
	if r.Namespace != "production" {
		t.Errorf("Namespace: got %q, want %q", r.Namespace, "production")
	}
	if r.Body == nil {
		t.Error("Body must not be nil")
	}
}

func TestParse_AbsentNamespaceIsEmpty(t *testing.T) {
	for _, kind := range []string{"Deployment", "ClusterRole", "StorageClass", "Node"} {
		doc := []byte("kind: " + kind + "\nmetadata:\n  name: test\n")
		resources, err := Parse([][]byte{doc})
		if err != nil {
			t.Fatalf("%s: unexpected error: %v", kind, err)
		}
		if resources[0].Namespace != "" {
			t.Errorf("%s: expected empty Namespace, got %q", kind, resources[0].Namespace)
		}
	}
}

func TestParse_ExplicitNamespacePreserved(t *testing.T) {
	doc := []byte("kind: Deployment\nmetadata:\n  name: api\n  namespace: staging\n")
	resources, err := Parse([][]byte{doc})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resources[0].Namespace != "staging" {
		t.Errorf("Namespace: got %q, want %q", resources[0].Namespace, "staging")
	}
}

func TestParse_MissingKind(t *testing.T) {
	docs := [][]byte{[]byte("metadata:\n  name: api\n")}
	_, err := Parse(docs)
	if err == nil {
		t.Fatal("expected error for missing kind, got nil")
	}
}

func TestParse_MissingMetadata(t *testing.T) {
	docs := [][]byte{[]byte("kind: Deployment\n")}
	_, err := Parse(docs)
	if err == nil {
		t.Fatal("expected error for missing metadata, got nil")
	}
}

func TestParse_MissingName(t *testing.T) {
	docs := [][]byte{[]byte("kind: Deployment\nmetadata:\n  namespace: default\n")}
	_, err := Parse(docs)
	if err == nil {
		t.Fatal("expected error for missing metadata.name, got nil")
	}
}

func TestParse_InvalidYAML(t *testing.T) {
	docs := [][]byte{[]byte("{")}
	_, err := Parse(docs)
	if err == nil {
		t.Fatal("expected error for invalid YAML, got nil")
	}
}

func TestParse_ErrorIncludesDocumentNumber(t *testing.T) {
	// The second document is invalid; the error must say "document 2" so the
	// user knows which file position to look at.
	docs := [][]byte{
		[]byte("kind: Deployment\nmetadata:\n  name: api\n"),
		[]byte("kind: Service\n"), // missing metadata
	}
	_, err := Parse(docs)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if got := err.Error(); len(got) == 0 {
		t.Fatal("error message is empty")
	}
	// Check the error mentions document 2.
	const want = "document 2"
	if !strings.Contains(err.Error(), want) {
		t.Errorf("error %q does not mention %q", err.Error(), want)
	}
}
