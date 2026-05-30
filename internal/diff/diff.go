package diff

import (
	"reflect"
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

// last returns the final segment of the path, or a zero PathSegment if empty.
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

// -----------------------------------------------------------------------

type ChangeType int

const (
	Removed  ChangeType = iota // resource present in before, absent in after
	Modified                   // resource present in both, at least one field differs
	Added                      // resource absent in before, present in after
)

// FieldChange records a single field that differs between before and after.
// A nil Before means the field was added; a nil After means it was removed.
// See the path encoding contract on FieldPath for how paths are constructed.
type FieldChange struct {
	Path   FieldPath
	Before any
	After  any
}

// Change is one entry per resource that was added, removed, or modified.
// Unchanged resources produce no Change. For Modified changes, Fields
// contains every leaf value that differed.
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

func keyOf(r parser.Resource) resourceKey {
	return resourceKey{Kind: r.Kind, Namespace: r.Namespace, Name: r.Name}
}

// compare matches resources by identity and returns one Change per resource
// that was added, removed, or modified. Unchanged resources produce no entry.
func Compare(before, after []parser.Resource) []Change {
	beforeMap := make(map[resourceKey]parser.Resource, len(before))
	for _, r := range before {
		beforeMap[keyOf(r)] = r
	}

	afterMap := make(map[resourceKey]parser.Resource, len(after))
	for _, r := range after {
		afterMap[keyOf(r)] = r
	}

	var changes []Change

	for k, r := range beforeMap {
		if _, ok := afterMap[k]; !ok {
			changes = append(changes, Change{
				Kind: r.Kind, Namespace: r.Namespace, Name: r.Name, Type: Removed,
			})
		}
	}

	for k, r := range afterMap {
		if _, ok := beforeMap[k]; !ok {
			changes = append(changes, Change{
				Kind: r.Kind, Namespace: r.Namespace, Name: r.Name, Type: Added,
			})
		}
	}

	for k, afterR := range afterMap {
		beforeR, ok := beforeMap[k]
		if !ok {
			continue
		}
		fields := diffBodies(beforeR.Body, afterR.Body)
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

// diffBodies returns all FieldChanges between two resource bodies.
// Results are sorted by path string for deterministic output.
func diffBodies(before, after map[string]any) []FieldChange {
	changes := walkMaps(nil, before, after)
	sort.Slice(changes, func(i, j int) bool {
		return changes[i].Path.String() < changes[j].Path.String()
	})
	return changes
}

func walkMaps(path FieldPath, before, after map[string]any) []FieldChange {
	var changes []FieldChange

	for key, beforeVal := range before {
		child := appendSeg(path, PathSegment{Kind: SegmentField, Value: key})
		if afterVal, ok := after[key]; ok {
			changes = append(changes, walkValues(child, beforeVal, afterVal)...)
		} else {
			// Key exists in before, absent in after: emit removal at this level.
			// Do not recurse — the contract requires one FieldChange per removed
			// object, not one per child field.
			changes = append(changes, FieldChange{Path: child, Before: beforeVal})
		}
	}

	for key, afterVal := range after {
		if _, ok := before[key]; !ok {
			child := appendSeg(path, PathSegment{Kind: SegmentField, Value: key})
			changes = append(changes, FieldChange{Path: child, After: afterVal})
		}
	}

	return changes
}

func walkValues(path FieldPath, before, after any) []FieldChange {
	if reflect.DeepEqual(before, after) {
		return nil
	}

	bMap, bIsMap := before.(map[string]any)
	aMap, aIsMap := after.(map[string]any)
	if bIsMap && aIsMap {
		return walkMaps(path, bMap, aMap)
	}

	// use named-list diffing if elements carry "name" keys,
	// otherwise treat the whole slice as a scalar value.
	bSlice, bIsSlice := before.([]any)
	aSlice, aIsSlice := after.([]any)
	if bIsSlice && aIsSlice {
		if hasNamedElements(bSlice) || hasNamedElements(aSlice) {
			return walkNamedList(path, bSlice, aSlice)
		}
		return []FieldChange{{Path: path, Before: before, After: after}}
	}

	return []FieldChange{{Path: path, Before: before, After: after}}
}

func walkNamedList(path FieldPath, before, after []any) []FieldChange {
	beforeByName := indexByName(before)
	afterByName := indexByName(after)

	var changes []FieldChange

	for name, beforeItem := range beforeByName {
		itemPath := appendSeg(path, PathSegment{Kind: SegmentNamedListItem, Value: name})
		if afterItem, ok := afterByName[name]; ok {
			bMap, bOK := beforeItem.(map[string]any)
			aMap, aOK := afterItem.(map[string]any)
			if bOK && aOK {
				changes = append(changes, walkMaps(itemPath, bMap, aMap)...)
			} else {
				changes = append(changes, walkValues(itemPath, beforeItem, afterItem)...)
			}
		} else {
			changes = append(changes, FieldChange{Path: itemPath, Before: beforeItem})
		}
	}

	for name, afterItem := range afterByName {
		if _, ok := beforeByName[name]; !ok {
			itemPath := appendSeg(path, PathSegment{Kind: SegmentNamedListItem, Value: name})
			changes = append(changes, FieldChange{Path: itemPath, After: afterItem})
		}
	}

	return changes
}

func appendSeg(path FieldPath, seg PathSegment) FieldPath {
	out := make(FieldPath, len(path)+1)
	copy(out, path)
	out[len(path)] = seg
	return out
}

// Kubernetes lists are homogeneous, so checking the
// first element is sufficient to decide whether the whole list should be
// diffed by name rather than treated as a scalar value.
func hasNamedElements(items []any) bool {
	if len(items) == 0 {
		return false
	}
	m, ok := items[0].(map[string]any)
	if !ok {
		return false
	}
	_, has := m["name"]
	return has
}

func indexByName(items []any) map[string]any {
	result := make(map[string]any, len(items))
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name, ok := m["name"].(string)
		if ok && name != "" {
			result[name] = m
		}
	}
	return result
}
