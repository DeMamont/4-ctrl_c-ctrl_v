package greenci

import (
	"bytes"
	"encoding/json"
)

// ToJSON renders the report as indented JSON without HTML escaping, so code
// snippets keep `=>` and `&&` instead of `\u003e` / `\u0026`.
func ToJSON(report FinalReport) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(report); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
