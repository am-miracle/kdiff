// loader reads YAML files from disk and splits multi-document files
// into individual documents. It knows nothing about Kubernetes, that's the
// parser's job. Its only responsibilities are I/O and document boundary detection
package loader

import (
	"bytes"
	"fmt"
	"os"
)

// load reads the file at path and returns its YAML documents
// multi-document files separated by --- are split into individual documents
// empty documents (including the implicit one before a leading ---) are dropped
func Load(path string) ([][]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	docs := splitDocuments(data)
	if len(docs) == 0 {
		return nil, fmt.Errorf("%s: file is empty or contains only document separators", path)
	}
	return docs, nil
}

// splitDocuments splits a YAML byte slice on --- document separators.
// A separator is a line that contains only "---" with optional surrounding
// whitespace. Empty documents produced by consecutive separators are dropped

func splitDocuments(data []byte) [][]byte {
	var docs [][]byte
	var cur bytes.Buffer

	flush := func() {
		if trimmed := bytes.TrimSpace(cur.Bytes()); len(trimmed) > 0 {
			doc := make([]byte, len(trimmed))
			copy(doc, trimmed)
			docs = append(docs, doc)
		}
		cur.Reset()
	}

	for line := range bytes.SplitSeq(data, []byte("\n")) {
		if bytes.Equal(bytes.TrimSpace(line), []byte("---")) {
			flush()
			continue
		}
		cur.Write(line)
		cur.WriteByte('\n')
	}
	flush()

	return docs
}
