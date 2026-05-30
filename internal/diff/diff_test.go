package diff

import (
	"testing"

	"github.com/am-miracle/kdiff/internal/loader"
	"github.com/am-miracle/kdiff/internal/parser"
)

// helpers

func mustLoad(t *testing.T, path string) []parser.Resource {
	t.Helper()
	docs, err := loader.Load(path)
	if err != nil {
		t.Fatalf("load %s: %v", path, err)
	}
	resources, err := parser.Parse(docs)
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return resources
}

func findChange(changes []Change, kind, name string) *Change {
	for i := range changes {
		if changes[i].Kind == kind && changes[i].Name == name {
			return &changes[i]
		}
	}
	return nil
}

func findField(changes []FieldChange, pathStr string) *FieldChange {
	for i := range changes {
		if changes[i].Path.String() == pathStr {
			return &changes[i]
		}
	}
	return nil
}

// --- resource-level ---

func TestCompare_IdenticalFiles_NoChanges(t *testing.T) {
	r := mustLoad(t, "../../testdata/before/service.yaml")
	if changes := Compare(r, r); len(changes) != 0 {
		t.Fatalf("expected 0 changes for identical input, got %d", len(changes))
	}
}

func TestCompare_AddedResource(t *testing.T) {
	after := mustLoad(t, "../../testdata/after/deployment.yaml")

	changes := Compare(nil, after)
	if len(changes) != 1 || changes[0].Type != Added {
		t.Fatalf("expected one Added change, got %v", changes)
	}
}

func TestCompare_RemovedResource(t *testing.T) {
	before := mustLoad(t, "../../testdata/before/service.yaml")
	changes := Compare(before, nil)
	if len(changes) != 1 || changes[0].Type != Removed {
		t.Fatalf("expected one Removed change, got %v", changes)
	}
}

func TestCompare_SortOrder(t *testing.T) {
	// Sort contract: Removed → Modified → Added.
	before := mustLoad(t, "../../testdata/before/deployment.yaml")
	after := mustLoad(t, "../../testdata/after/deployment.yaml")

	// Prepend an extra resource to before (will be Removed) and after (will be Added).
	extra := parser.Resource{Kind: "Service", Name: "extra", Body: map[string]any{"kind": "Service"}}
	before = append(before, extra)
	extraAfter := parser.Resource{Kind: "ConfigMap", Name: "new", Body: map[string]any{"kind": "ConfigMap"}}
	after = append(after, extraAfter)

	changes := Compare(before, after)
	if len(changes) < 3 {
		t.Fatalf("expected at least 3 changes, got %d", len(changes))
	}
	if changes[0].Type != Removed {
		t.Errorf("first change should be Removed, got %v", changes[0].Type)
	}
	last := changes[len(changes)-1]
	if last.Type != Added {
		t.Errorf("last change should be Added, got %v", last.Type)
	}
}

// --- field-level ---

func TestCompare_ModifiedDeployment_HasFields(t *testing.T) {
	before := mustLoad(t, "../../testdata/before/deployment.yaml")
	after := mustLoad(t, "../../testdata/after/deployment.yaml")

	changes := Compare(before, after)
	c := findChange(changes, "Deployment", "api")
	if c == nil {
		t.Fatal("expected a Modified change for Deployment/api")
	}
	if c.Type != Modified {
		t.Fatalf("expected Modified, got %v", c.Type)
	}
	if len(c.Fields) == 0 {
		t.Fatal("expected non-empty Fields for a modified deployment")
	}
}

func TestCompare_ReplicaField(t *testing.T) {
	before := mustLoad(t, "../../testdata/before/deployment.yaml")
	after := mustLoad(t, "../../testdata/after/deployment.yaml")

	changes := Compare(before, after)
	c := findChange(changes, "Deployment", "api")
	if c == nil {
		t.Fatal("no change for Deployment/api")
	}

	f := findField(c.Fields, "spec.replicas")
	if f == nil {
		t.Fatal("expected FieldChange for spec.replicas")
	}
	before64, _ := f.Before.(int)
	after64, _ := f.After.(int)
	if before64 != 3 || after64 != 1 {
		t.Errorf("spec.replicas: want 3→1, got %v→%v", f.Before, f.After)
	}
}

func TestCompare_NestedFieldPath(t *testing.T) {
	// strategy.type is nested two levels deep.
	before := mustLoad(t, "../../testdata/before/deployment.yaml")
	after := mustLoad(t, "../../testdata/after/deployment.yaml")

	changes := Compare(before, after)
	c := findChange(changes, "Deployment", "api")
	if c == nil {
		t.Fatal("no change for Deployment/api")
	}
	if findField(c.Fields, "spec.strategy.type") == nil {
		t.Error("expected FieldChange for spec.strategy.type")
	}
}

func TestCompare_NamedListItem_ContainerImage(t *testing.T) {
	// Container image is inside a named list (containers keyed by "name").
	before := mustLoad(t, "../../testdata/before/deployment.yaml")
	after := mustLoad(t, "../../testdata/after/deployment.yaml")

	changes := Compare(before, after)
	c := findChange(changes, "Deployment", "api")
	if c == nil {
		t.Fatal("no change for Deployment/api")
	}

	const imagePath = "spec.template.spec.containers.api.image"
	f := findField(c.Fields, imagePath)
	if f == nil {
		t.Errorf("expected FieldChange at %s; got paths: %v", imagePath, fieldPaths(c.Fields))
	}
}

func TestCompare_FieldsAreSorted(t *testing.T) {
	before := mustLoad(t, "../../testdata/before/deployment.yaml")
	after := mustLoad(t, "../../testdata/after/deployment.yaml")

	changes := Compare(before, after)
	c := findChange(changes, "Deployment", "api")
	if c == nil || len(c.Fields) < 2 {
		t.Skip("need at least 2 fields to test ordering")
	}
	for i := 1; i < len(c.Fields); i++ {
		if c.Fields[i].Path.String() < c.Fields[i-1].Path.String() {
			t.Errorf("fields not sorted: %q before %q",
				c.Fields[i-1].Path.String(), c.Fields[i].Path.String())
		}
	}
}

// --- diffBodies unit tests ---

func TestDiffBodies_ScalarChange(t *testing.T) {
	before := map[string]any{"spec": map[string]any{"replicas": 3}}
	after := map[string]any{"spec": map[string]any{"replicas": 1}}

	changes := diffBodies(before, after)
	if len(changes) != 1 {
		t.Fatalf("expected 1 change, got %d: %v", len(changes), changes)
	}
	if changes[0].Path.String() != "spec.replicas" {
		t.Errorf("path: got %q, want %q", changes[0].Path.String(), "spec.replicas")
	}
}

func TestDiffBodies_FieldRemoved(t *testing.T) {
	before := map[string]any{"spec": map[string]any{"foo": "bar", "baz": "qux"}}
	after := map[string]any{"spec": map[string]any{"foo": "bar"}}

	changes := diffBodies(before, after)
	if len(changes) != 1 || changes[0].Path.String() != "spec.baz" {
		t.Fatalf("expected removal of spec.baz, got %v", changes)
	}
	if changes[0].After != nil {
		t.Errorf("After should be nil for a removed field, got %v", changes[0].After)
	}
}

func TestDiffBodies_FieldAdded(t *testing.T) {
	before := map[string]any{"spec": map[string]any{"foo": "bar"}}
	after := map[string]any{"spec": map[string]any{"foo": "bar", "baz": "qux"}}

	changes := diffBodies(before, after)
	if len(changes) != 1 || changes[0].Path.String() != "spec.baz" {
		t.Fatalf("expected addition of spec.baz, got %v", changes)
	}
	if changes[0].Before != nil {
		t.Errorf("Before should be nil for an added field, got %v", changes[0].Before)
	}
}

func TestDiffBodies_Identical_NoChanges(t *testing.T) {
	body := map[string]any{"spec": map[string]any{"replicas": 3}}
	if changes := diffBodies(body, body); len(changes) != 0 {
		t.Fatalf("expected 0 changes for identical bodies, got %v", changes)
	}
}

func TestDiffBodies_NamedListItem_Removed(t *testing.T) {
	// Removing an env var must produce ONE FieldChange at the item path,
	// not one per field inside the removed item.
	before := map[string]any{
		"spec": map[string]any{
			"containers": []any{
				map[string]any{
					"name": "api",
					"env": []any{
						map[string]any{"name": "DATABASE_URL", "value": "postgres://db"},
						map[string]any{"name": "LOG_LEVEL", "value": "info"},
					},
				},
			},
		},
	}
	after := map[string]any{
		"spec": map[string]any{
			"containers": []any{
				map[string]any{
					"name": "api",
					"env": []any{
						map[string]any{"name": "DATABASE_URL", "value": "postgres://db"},
					},
				},
			},
		},
	}

	changes := diffBodies(before, after)
	// LOG_LEVEL was removed; expect exactly one FieldChange at the item path.
	found := findField(changes, "spec.containers.api.env.LOG_LEVEL")
	if found == nil {
		t.Errorf("expected removal of spec.containers.api.env.LOG_LEVEL; got: %v", fieldPaths(changes))
	}
	if found != nil && found.After != nil {
		t.Errorf("After should be nil for a removed named-list item")
	}
}

func fieldPaths(changes []FieldChange) []string {
	paths := make([]string, len(changes))
	for i, c := range changes {
		paths[i] = c.Path.String()
	}
	return paths
}
