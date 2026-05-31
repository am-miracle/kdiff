package diff

import (
	"reflect"
	"sort"
)

// bodyForDiff returns a version of the resource body with metadata.namespace
// stripped. Namespace is an identity field already captured in the Change
// struct; including it in the body diff would produce false positives when one
// manifest omits the field and the other sets it to "default", both describe
// the same resource and Compare has already normalised them for identity.
func bodyForDiff(body map[string]any) map[string]any {
	meta, ok := body["metadata"].(map[string]any)
	if !ok {
		return body
	}
	if _, hasNS := meta["namespace"]; !hasNS {
		return body
	}
	// shallow-copy the top level and metadata to avoid mutating parsed data
	newMeta := make(map[string]any, len(meta))
	for k, v := range meta {
		if k != "namespace" {
			newMeta[k] = v
		}
	}
	out := make(map[string]any, len(body))
	for k, v := range body {
		out[k] = v
	}
	out["metadata"] = newMeta
	return out
}

// diffBodies returns all FieldChanges between two resource bodies
//
// Path contract:
//   - map keys append one SegmentField per nested field
//   - lists whose first element has a string "name" field are diffed by name
//     and append one SegmentNamedListItem with that name
//   - removing a whole object or named list item emits one FieldChange at that
//     object path rather than one FieldChange per child field
//
// Results are sorted by path string for deterministic output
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
			// key exists in before, absent in after: emit removal at this level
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
		if shouldDiffNamedList(bSlice, aSlice) {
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

// appendSeg returns a new FieldPath with seg appended, never modifying path
// Recursive callers share the same root path slice; always allocating fresh
// memory here prevents aliasing across sibling branches
func appendSeg(path FieldPath, seg PathSegment) FieldPath {
	out := make(FieldPath, len(path)+1)
	copy(out, path)
	out[len(path)] = seg
	return out
}

// shouldDiffNamedList reports whether both lists are safe to diff by "name".
// If either side contains elements without a valid string name, we fall back
// to treating the whole list as a scalar diff rather than silently dropping
// unnamed elements.
func shouldDiffNamedList(before, after []any) bool {
	beforeNamed, beforeValid := namedListStatus(before)
	afterNamed, afterValid := namedListStatus(after)
	if !beforeValid || !afterValid {
		return false
	}
	return beforeNamed || afterNamed
}

// namedListStatus reports whether the list contains named map elements and
// whether every element is safe for name-based diffing.
func namedListStatus(items []any) (hasNamed bool, valid bool) {
	valid = true
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			return false, false
		}
		name, ok := m["name"].(string)
		if !ok || name == "" {
			return false, false
		}
		hasNamed = true
	}
	return hasNamed, true
}

// indexByName builds a name→element map for a named list. Elements without
// a string "name" field are silently skipped.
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
