package webapi

import "encoding/json"

// jsonUnmarshal is the single decoder the API uses, so every payload is read
// with the same (non-HTML-escaping) rules.
func jsonUnmarshal(data []byte, dst any) error {
	return json.Unmarshal(data, dst)
}
