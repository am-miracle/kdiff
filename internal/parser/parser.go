package parser

import (
	"errors"
	"fmt"

	"gopkg.in/yaml.v3"
)

type Resource struct {
	Kind      string
	Namespace string
	Name      string
	Body      map[string]any
}

// every document must be a valid Kubernetes manifest with at least kind and metadata.name. The first
// document that fails to parse stops processing and returns an error.
func Parse(docs [][]byte) ([]Resource, error) {
	resources := make([]Resource, 0, len(docs))
	for i, doc := range docs {
		r, err := parseOne(doc)
		if err != nil {
			return nil, fmt.Errorf("document %d: %w", i+1, err)
		}
		resources = append(resources, r)
	}
	return resources, nil
}

func parseOne(doc []byte) (Resource, error) {
	var body map[string]any
	if err := yaml.Unmarshal(doc, &body); err != nil {
		return Resource{}, fmt.Errorf("invalid YAML: %w", err)
	}
	if len(body) == 0 {
		return Resource{}, errors.New("empty document")
	}

	kind, _ := body["kind"].(string)
	if kind == "" {
		return Resource{}, errors.New("missing or empty 'kind'")
	}

	meta, _ := body["metadata"].(map[string]any)
	if meta == nil {
		return Resource{}, errors.New("missing 'metadata'")
	}

	name, _ := meta["name"].(string)
	if name == "" {
		return Resource{}, errors.New("missing or empty 'metadata.name'")
	}

	namespace, _ := meta["namespace"].(string)

	return Resource{
		Kind:      kind,
		Namespace: namespace,
		Name:      name,
		Body:      body,
	}, nil
}
