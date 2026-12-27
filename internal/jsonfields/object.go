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
	return Visit(r, func(name string, dec *json.Decoder) error {
		dst := fields[name]
		if dst == nil {
			return Skip(dec)
		}
		return dec.Decode(dst)
	})
}

// Unique reads an object and rejects repeated recognized keys after JSON unescaping.
// Unknown fields are ignored, as in Object.
func Unique(r io.Reader, fields map[string]any) error {
	seen := make(map[string]bool)
	return Visit(r, func(name string, dec *json.Decoder) error {
		dst := fields[name]
		if dst == nil {
			return Skip(dec)
		}
		if seen[name] {
			return ErrDuplicate
		}
		seen[name] = true
		return dec.Decode(dst)
	})
}

// ErrDuplicate signals a repeated key without exposing manifest contents.
var ErrDuplicate = errors.New("duplicate JSON field")

// Skip consumes one value without retaining a copy.
func Skip(dec *json.Decoder) error { return dec.Decode(&discard{}) }

// Visit reads one object. The callback must consume exactly one value per key.
func Visit(r io.Reader, member func(string, *json.Decoder) error) error {
	dec := json.NewDecoder(r)
	start, err := dec.Token()
	if err != nil || start != json.Delim('{') {
		return errObject
	}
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
		if err := member(name, dec); err != nil {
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
