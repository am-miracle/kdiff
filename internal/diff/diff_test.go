package diff

import (
	"strings"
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

// --- CheckDuplicates ---

func TestCheckDuplicates_Empty(t *testing.T) {
	if err := CheckDuplicates(nil); err != nil {
		t.Fatalf("expected no error for empty slice, got %v", err)
	}
}

func TestCheckDuplicates_NoDuplicates(t *testing.T) {
	resources := []parser.Resource{
		{Kind: "Deployment", Namespace: "prod", Name: "api"},
		{Kind: "Service", Namespace: "prod", Name: "api"},
		{Kind: "Deployment", Namespace: "staging", Name: "api"},
	}
	if err := CheckDuplicates(resources); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
}

func TestCheckDuplicates_SingleDuplicate(t *testing.T) {
	resources := []parser.Resource{
		{Kind: "Deployment", Namespace: "prod", Name: "api"},
		{Kind: "Deployment", Namespace: "prod", Name: "api"},
	}
	err := CheckDuplicates(resources)
	if err == nil {
		t.Fatal("expected error for duplicate resource, got nil")
	}
	if !strings.Contains(err.Error(), "Deployment/prod/api") {
		t.Errorf("error should name the duplicate resource, got: %v", err)
	}
}

func TestCheckDuplicates_OmittedNamespaceMatchesExplicitDefault(t *testing.T) {
	resources := []parser.Resource{
		{Kind: "Deployment", Namespace: "", Name: "api"},
		{Kind: "Deployment", Namespace: "default", Name: "api"},
	}

	err := CheckDuplicates(resources)
	if err == nil {
		t.Fatal("expected error for omitted vs explicit default namespace duplicate, got nil")
	}
	if !strings.Contains(err.Error(), "Deployment/default/api") {
		t.Errorf("error should report canonical default namespace identity, got: %v", err)
	}
}

func TestCheckDuplicates_TriplicateReportedOnce(t *testing.T) {
	resources := []parser.Resource{
		{Kind: "Deployment", Name: "api"},
		{Kind: "Deployment", Name: "api"},
		{Kind: "Deployment", Name: "api"},
	}
	err := CheckDuplicates(resources)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	// The same identity must appear only once in the error message.
	count := strings.Count(err.Error(), "Deployment/default/api")
	if count != 1 {
		t.Errorf("expected identity to appear once in error, got %d: %v", count, err)
	}
}

func TestCheckDuplicates_MultipleDifferentDuplicates(t *testing.T) {
	resources := []parser.Resource{
		{Kind: "Deployment", Name: "api"},
		{Kind: "Service", Name: "api"},
		{Kind: "Deployment", Name: "api"},
		{Kind: "Service", Name: "api"},
	}
	err := CheckDuplicates(resources)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !strings.Contains(err.Error(), "Deployment/default/api") {
		t.Errorf("error should mention Deployment/default/api, got: %v", err)
	}
	if !strings.Contains(err.Error(), "Service/default/api") {
		t.Errorf("error should mention Service/default/api, got: %v", err)
	}
}

func TestCheckDuplicates_NamespacedKindsReportCanonicalDefaultNamespace(t *testing.T) {
	resources := []parser.Resource{
		{Kind: "ConfigMap", Name: "config"},
		{Kind: "ConfigMap", Name: "config"},
	}
	err := CheckDuplicates(resources)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !strings.Contains(err.Error(), "ConfigMap/default/config") {
		t.Errorf("expected ConfigMap/default/config in error, got: %v", err)
	}
}

func TestCheckDuplicates_ClusterScopedDefaultNamespaceStillDistinct(t *testing.T) {
	resources := []parser.Resource{
		{Kind: "Node", Namespace: "", Name: "worker-1"},
		{Kind: "Node", Namespace: "default", Name: "worker-1"},
	}

	if err := CheckDuplicates(resources); err != nil {
		t.Fatalf("expected no duplicate error for cluster-scoped raw namespace mismatch, got %v", err)
	}
}

// --- resource-level ---

func TestCompare_IdenticalFiles_NoChanges(t *testing.T) {
	r := mustLoad(t, "../../testdata/before/service.yaml")
	if changes := Compare(r, r); len(changes) != 0 {
		t.Fatalf("expected 0 changes for identical input, got %d", len(changes))
	}
}

func TestCompare_OmittedNamespaceMatchesExplicitDefault(t *testing.T) {
	// A manifest that omits metadata.namespace and one that sets it to "default"
	// describe the same resource. The differ must match them rather than
	// producing a false Added + Removed pair.
	withoutNS := parser.Resource{
		Kind: "Deployment", Namespace: "", Name: "api",
		Body: map[string]any{"spec": map[string]any{"replicas": 3}},
	}
	withDefault := parser.Resource{
		Kind: "Deployment", Namespace: "default", Name: "api",
		Body: map[string]any{"spec": map[string]any{"replicas": 3}},
	}

	changes := Compare([]parser.Resource{withoutNS}, []parser.Resource{withDefault})
	if len(changes) != 0 {
		t.Errorf("expected no changes (same resource), got %d: %+v", len(changes), changes)
	}
}

func TestCompare_OmittedNamespaceDoesNotProduceModified(t *testing.T) {
	// When the raw bodies differ only because one includes metadata.namespace: "default"
	// and the other omits it, there must be zero changes — not a false Modified.
	// This is the realistic parsed case; the previous test used synthetic bodies
	// without a metadata map and did not catch this.
	withoutNS := parser.Resource{
		Kind: "Deployment", Namespace: "", Name: "api",
		Body: map[string]any{
			"kind":     "Deployment",
			"metadata": map[string]any{"name": "api"},
			"spec":     map[string]any{"replicas": 3},
		},
	}
	withDefault := parser.Resource{
		Kind: "Deployment", Namespace: "default", Name: "api",
		Body: map[string]any{
			"kind":     "Deployment",
			"metadata": map[string]any{"name": "api", "namespace": "default"},
			"spec":     map[string]any{"replicas": 3},
		},
	}

	changes := Compare([]parser.Resource{withoutNS}, []parser.Resource{withDefault})
	if len(changes) != 0 {
		t.Errorf("expected no changes when only difference is omitted vs explicit 'default' namespace, got %d: %+v", len(changes), changes)
	}
}

func TestCompare_ClusterScopedDoesNotMatchExplicitDefault(t *testing.T) {
	withoutNS := parser.Resource{
		Kind: "Node", Namespace: "", Name: "worker-1",
		Body: map[string]any{"spec": map[string]any{}},
	}
	withDefault := parser.Resource{
		Kind: "Node", Namespace: "default", Name: "worker-1",
		Body: map[string]any{"spec": map[string]any{}},
	}

	changes := Compare([]parser.Resource{withoutNS}, []parser.Resource{withDefault})
	if len(changes) != 2 {
		t.Fatalf("expected Removed + Added for cluster-scoped namespace mismatch, got %d: %+v", len(changes), changes)
	}
	if changes[0].Type != Removed || changes[1].Type != Added {
		t.Fatalf("expected Removed then Added, got %+v", changes)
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

func TestDiffBodies_MixedNamedListFallsBackToWholeListDiff(t *testing.T) {
	before := map[string]any{
		"spec": map[string]any{
			"containers": []any{
				map[string]any{"name": "api", "image": "api:v1"},
				map[string]any{"image": "sidecar:v1"},
			},
		},
	}
	after := map[string]any{
		"spec": map[string]any{
			"containers": []any{
				map[string]any{"name": "api", "image": "api:v2"},
				map[string]any{"image": "sidecar:v1"},
			},
		},
	}

	changes := diffBodies(before, after)
	if len(changes) != 1 {
		t.Fatalf("expected one whole-list change, got %d: %v", len(changes), changes)
	}
	if got := changes[0].Path.String(); got != "spec.containers" {
		t.Fatalf("expected fallback path spec.containers, got %q", got)
	}
}

func fieldPaths(changes []FieldChange) []string {
	paths := make([]string, len(changes))
	for i, c := range changes {
		paths[i] = c.Path.String()
	}
	return paths
}
