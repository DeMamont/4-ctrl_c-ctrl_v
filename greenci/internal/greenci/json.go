package greenci

import (
	"bytes"
	"encoding/json"
)

// ToJSON renders the report as indented JSON without HTML escaping, so code
// snippets keep `=>` and `&&` instead of `\u003e` / `\u0026`.
func ToJSON(report FinalReport) ([]byte, error) {
	return marshalCanonical(report)
}

// marshalCanonical encodes any payload with the one configuration used for every
// JSON output, so two commands never disagree on escaping or indentation.
func marshalCanonical(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
