package diff

import (
	"fmt"
	"sort"
	"strings"

	"github.com/am-miracle/kdiff/internal/parser"
)

type SegmentKind int

const (
	SegmentField         SegmentKind = iota // a regular map key: spec, replicas, image
	SegmentNamedListItem                    // an array element keyed by its "name" field
)

type PathSegment struct {
	Kind  SegmentKind
	Value string
}

type FieldPath []PathSegment

func (p FieldPath) String() string {
	parts := make([]string, len(p))
	for i, s := range p {
		parts[i] = s.Value
	}
	return strings.Join(parts, ".")
}

// Last returns the final segment of the path, or a zero PathSegment if empty.
func (p FieldPath) Last() PathSegment {
	if len(p) == 0 {
		return PathSegment{}
	}
	return p[len(p)-1]
}

// ParentValue returns the Value of the segment immediately before the last one.
func (p FieldPath) ParentValue() string {
	if len(p) < 2 {
		return ""
	}
	return p[len(p)-2].Value
}

// Equals reports whether the path consists of exactly the given segment values.
func (p FieldPath) Equals(values ...string) bool {
	if len(p) != len(values) {
		return false
	}
	for i, s := range p {
		if s.Value != values[i] {
			return false
		}
	}
	return true
}

// ContainsSequence reports whether the given values appear as consecutive
// segment values anywhere in the path.
func (p FieldPath) ContainsSequence(values ...string) bool {
	if len(values) == 0 || len(values) > len(p) {
		return false
	}
outer:
	for i := range p[:len(p)-len(values)+1] {
		for j, v := range values {
			if p[i+j].Value != v {
				continue outer
			}
		}
		return true
	}
	return false
}

// ParsePath converts a dotted string into a FieldPath with all SegmentField
// segments. Used in tests to construct paths without a real differ.
func ParsePath(s string) FieldPath {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ".")
	path := make(FieldPath, len(parts))
	for i, p := range parts {
		path[i] = PathSegment{Kind: SegmentField, Value: p}
	}
	return path
}

type ChangeType int

const (
	Removed  ChangeType = iota // resource present in before, absent in after
	Modified                   // resource present in both, at least one field differs
	Added                      // resource absent in before, present in after
)

type FieldChange struct {
	Path   FieldPath
	Before any
	After  any
}

type Change struct {
	Kind      string
	Namespace string
	Name      string
	Type      ChangeType
	Fields    []FieldChange
}

type resourceKey struct {
	Kind      string
	Namespace string
	Name      string
}

var clusterScopedKinds = map[string]bool{
	"APIService":                    true,
	"CSIDriver":                     true,
	"CSINode":                       true,
	"ClusterRole":                   true,
	"ClusterRoleBinding":            true,
	"CustomResourceDefinition":      true,
	"IngressClass":                  true,
	"MutatingWebhookConfiguration":  true,
	"Namespace":                     true,
	"Node":                          true,
	"PersistentVolume":              true,
	"PriorityClass":                 true,
	"RuntimeClass":                  true,
	"StorageClass":                  true,
	"ValidatingAdmissionPolicy":     true,
	"ValidatingWebhookConfiguration": true,
	"VolumeAttachment":              true,
}

func keyOf(r parser.Resource) resourceKey {
	return resourceKey{Kind: r.Kind, Namespace: r.Namespace, Name: r.Name}
}

func canonicalNamespace(kind, namespace string) string {
	if clusterScopedKinds[kind] {
		return namespace
	}
	if namespace == "" {
		return "default"
	}
	return namespace
}

func canonicalKeyOf(r parser.Resource) resourceKey {
	return resourceKey{
		Kind:      r.Kind,
		Namespace: canonicalNamespace(r.Kind, r.Namespace),
		Name:      r.Name,
	}
}

// CheckDuplicates returns an error if any two resources in the slice share the
// same Kind/Namespace/Name identity. Kubernetes treats duplicates as undefined
// behaviour; a diff against silently-overwritten data would be misleading.
func CheckDuplicates(resources []parser.Resource) error {
	seen := make(map[resourceKey]struct{}, len(resources))
	reported := make(map[resourceKey]struct{})
	var dups []string
	for _, r := range resources {
		k := canonicalKeyOf(r)
		if _, exists := seen[k]; exists {
			if _, already := reported[k]; !already {
				reported[k] = struct{}{}
				dups = append(dups, resourceKeyID(k))
			}
		} else {
			seen[k] = struct{}{}
		}
	}
	if len(dups) == 0 {
		return nil
	}
	if len(dups) == 1 {
		return fmt.Errorf("duplicate resource: %s", dups[0])
	}
	return fmt.Errorf("duplicate resources: %s", strings.Join(dups, ", "))
}

func resourceKeyID(k resourceKey) string {
	if k.Namespace == "" {
		return k.Kind + "/" + k.Name
	}
	return k.Kind + "/" + k.Namespace + "/" + k.Name
}

// Compare matches resources by identity and returns one Change per resource
// that was added, removed, or modified. Unchanged resources produce no entry.
func Compare(before, after []parser.Resource) []Change {
	beforeMap := make(map[resourceKey]parser.Resource, len(before))
	for _, r := range before {
		beforeMap[canonicalKeyOf(r)] = r
	}

	afterMap := make(map[resourceKey]parser.Resource, len(after))
	for _, r := range after {
		afterMap[canonicalKeyOf(r)] = r
	}

	var changes []Change
	matchedAfter := make(map[resourceKey]bool, len(afterMap))

	for k, r := range beforeMap {
		afterR, ok := afterMap[k]
		if !ok {
			changes = append(changes, Change{
				Kind: r.Kind, Namespace: r.Namespace, Name: r.Name, Type: Removed,
			})
			continue
		}
		matchedAfter[k] = true

		fields := diffBodies(bodyForDiff(r.Body), bodyForDiff(afterR.Body))
		if len(fields) > 0 {
			changes = append(changes, Change{
				Kind:      afterR.Kind,
				Namespace: afterR.Namespace,
				Name:      afterR.Name,
				Type:      Modified,
				Fields:    fields,
			})
		}
	}

	for k, r := range afterMap {
		if matchedAfter[k] {
			continue
		}
		changes = append(changes, Change{
			Kind: r.Kind, Namespace: r.Namespace, Name: r.Name, Type: Added,
		})
	}

	sort.Slice(changes, func(i, j int) bool {
		ci, cj := changes[i], changes[j]
		if ci.Type != cj.Type {
			return ci.Type < cj.Type
		}
		if ci.Kind != cj.Kind {
			return ci.Kind < cj.Kind
		}
		if ci.Namespace != cj.Namespace {
			return ci.Namespace < cj.Namespace
		}
		return ci.Name < cj.Name
	})

	return changes
}
