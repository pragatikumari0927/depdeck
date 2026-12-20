// Package jsonfields decodes exact wire keys at registry trust boundaries.
package jsonfields

import (
	"encoding/json"
	"errors"
	"io"
)

// Object reads one object. Unlike struct decoding, it never matches keys
// case-insensitively. Ignore unknown values without retaining them in a
// RawMessage map (npm metadata can be up to 128 MiB).
func Object(r io.Reader, fields map[string]any) error {
	dec := json.NewDecoder(r)
	start, err := dec.Token()
	if err != nil || start != json.Delim('{') {
		return errObject
	}
	var skip discard
	// Read the closing delimiter directly. More can hide a timeout at
	// a field boundary, then a second read can replace the transport error.
	for {
		key, err := dec.Token()
		if err != nil {
			return errObject
		}
		if key == json.Delim('}') {
			break
		}
		name, ok := key.(string)
		if !ok {
			return errObject
		}
		dst := fields[name]
		if dst == nil {
			dst = &skip
		}
		if err := dec.Decode(dst); err != nil {
			return err
		}
	}
	if _, err := dec.Token(); err != io.EOF {
		return errObject
	}
	return nil
}

var errObject = errors.New("invalid JSON object")

type discard struct{}

func (*discard) UnmarshalJSON([]byte) error { return nil }
