package render

import (
	"bytes"
	"strings"
	"testing"

	"github.com/pragatikumari0927/depdeck/pkg/types"
)

func TestAppendixHTMLBoundary(t *testing.T) {
	data := types.DeckData{Additional: &types.Appendix{
		Coverage: map[string]string{"peer": "complete"},
		Entries:  []types.Declaration{{Kind: "peer", Name: "host", DeclaredVersion: "<img src=x onerror=alert(1)>", Optional: new(false)}},
	}}
	var buf bytes.Buffer
	if err := (Options{}).Deck(data, &buf); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "&lt;img src=x") || strings.Contains(buf.String(), "<img src=x") || !strings.Contains(buf.String(), "<dd>Required</dd>") {
		t.Fatal("unsafe or incorrect peer row")
	}
	row := &data.Additional.Entries[0]
	row.DeclaredVersion += strings.Repeat("x", (512<<10)-buf.Len())
	buf.Reset()
	if err := (Options{}).Deck(data, &buf); err != nil || buf.Len() != 512<<10 {
		t.Fatalf("at limit: %d, %v", buf.Len(), err)
	}
	row.DeclaredVersion += "x"
	buf.Reset()
	if err := (Options{}).Deck(data, &buf); err == nil || buf.Len() != 0 {
		t.Fatalf("over limit leaked bytes: %d, %v", buf.Len(), err)
	}
}
