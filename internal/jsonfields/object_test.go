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

func TestUniqueRecognizedFields(t *testing.T) {
	var n int
	fields := map[string]any{"x": &n}
	for _, s := range []string{`{"x":0,"x":1}`, `{"x":null,"\u0078":1}`} {
		if err := Unique(strings.NewReader(s), fields); err != ErrDuplicate {
			t.Fatalf("got %v for %s", err, s)
		}
	}
	if err := Unique(strings.NewReader(`{"X":1,"X":2,"x":3}`), fields); err != nil || n != 3 {
		t.Fatalf("case variants: %d, %v", n, err)
	}
	if err := Object(strings.NewReader(`{"x":1,"x":2}`), fields); err != nil || n != 2 {
		t.Fatalf("ordinary decoder changed: %d, %v", n, err)
	}
}
