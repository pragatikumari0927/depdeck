package jsonfields

import (
	"strings"
	"testing"
)

func TestObject(t *testing.T) {
	for _, bad := range []string{"", "null", "[]", `{"x":1}{}`, `{"x":`, `{"x":1,}`, `{"x":"1"}`, `{"unknown":[}`} {
		var n int
		if Object(strings.NewReader(bad), map[string]any{"x": &n}) == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	var n int
	reader := strings.NewReader(`{"other":[{"x":1}],"\u0078":2,"X":3} `)
	if err := Object(reader, map[string]any{"x": &n}); err != nil || n != 2 {
		t.Fatalf("x=%d, err=%v", n, err)
	}
}
