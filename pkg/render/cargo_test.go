package render

import (
	"bytes"
	"strings"
	"testing"

	"github.com/pragatikumari0927/depdeck/pkg/types"
)

func TestCargoEscapingAndBounds(t *testing.T) {
	data := types.CargoInventory{Package: types.CargoPackage{Name: "<script>alert(1)</script>"}}
	empty, err := Cargo(data)
	if err != nil || !bytes.Contains(empty, []byte("No direct declarations")) {
		t.Fatalf("empty Deck: %v", err)
	}
	card := types.CargoDeclaration{Name: "<img src=x>", Package: "vite", Target: "</dd><script>bad()</script>", Role: "build", SourceKind: "git", Requirement: "<2"}
	data.Declarations = []types.CargoDeclaration{card}
	got, err := Cargo(data)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"<img", "<script>bad", "<script>alert", "art-vite", "Rarity Atlas", "Weekly downloads", "Chaos", "data-rarity=\"Unknown\""} {
		if bytes.Contains(got, []byte(bad)) {
			t.Errorf("unexpected %q", bad)
		}
	}
	for _, want := range []string{"&lt;img", "&lt;script&gt;", "&lt;2", "data-tag=\"build\"", "art-fallback-", "Git"} {
		if !bytes.Contains(got, []byte(want)) {
			t.Errorf("missing %q", want)
		}
	}
	twice, err := Cargo(data)
	if err != nil || !bytes.Equal(got, twice) {
		t.Fatal("unstable HTML")
	}
	card.Name = strings.Repeat("&", 1024)
	card.Target = card.Name
	data.Declarations = make([]types.CargoDeclaration, 256)
	for i := range data.Declarations {
		data.Declarations[i] = card
	}
	if partial, err := Cargo(data); err == nil || len(partial) != 0 {
		t.Fatal("oversized HTML exposed")
	}
}

func TestCargoMeasurementSummary(t *testing.T) {
	zero := types.CargoDeclaration{
		Name: "empty", Package: "empty", Role: "normal", LockedVersion: "1.0.0",
		SizeStatus: "verified", Size: &types.CargoSize{ArchiveBytes: 100, ContentBytes: 0},
	}
	dev := zero
	dev.Role = "dev"
	missing := types.CargoDeclaration{Name: "missing", Package: "missing", Role: "normal", SizeStatus: "unavailable"}
	for _, tc := range []struct {
		name  string
		cards []types.CargoDeclaration
		want  string
	}{
		{"empty", nil, "0 of 0 Cards measured · 0 distinct crate versions"},
		{"unavailable", []types.CargoDeclaration{missing}, "0 of 1 Card measured · 0 distinct crate versions"},
		{"known zero", []types.CargoDeclaration{zero}, "1 of 1 Card measured · 1 distinct crate version"},
		{"two roles", []types.CargoDeclaration{zero, dev}, "2 of 2 Cards measured · 1 distinct crate version"},
		{"partial", []types.CargoDeclaration{zero, missing}, "1 of 2 Cards measured · 1 distinct crate version"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := Cargo(types.CargoInventory{WeightsRequested: true, Declarations: tc.cards})
			if err != nil {
				t.Fatal(err)
			}
			_, rest, ok := strings.Cut(string(out), `<p class="weight-coverage">`)
			got, _, _ := strings.Cut(rest, "</p>")
			if !ok || got != tc.want {
				t.Errorf("measurement summary = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestCargoRanking(t *testing.T) {
	data := types.CargoInventory{WeightsRequested: true, Package: types.CargoPackage{Name: "declared"}}
	for _, pkg := range []string{"z", "a", "b", "c", "d", "e", "a", "missing"} {
		d := types.CargoDeclaration{Name: pkg, Package: pkg, Role: "normal", LockedVersion: "1.0.0", SizeStatus: "verified", Size: &types.CargoSize{ArchiveBytes: 155, ContentBytes: 1024}}
		if pkg == "missing" {
			d.Size = nil
			d.SizeStatus = "unavailable"
		}
		if pkg == "z" {
			d.Size.ContentBytes = 2048
		}
		if len(data.Declarations) == 6 {
			d.Role = "dev"
		}
		data.Declarations = append(data.Declarations, d)
	}
	out, err := Cargo(data)
	if err != nil {
		t.Fatal(err)
	}
	html := string(out)
	if !strings.Contains(html, "7 of 8 Cards measured · 6 distinct crate versions") || strings.Count(html, "<bdi>") != 5 || strings.Contains(html, "<bdi>e</bdi>") ||
		!strings.Contains(html, "<dt>Runtime</dt><dd>7</dd>") || !strings.Contains(html, "<dt>Development</dt><dd>1</dd>") {
		t.Fatal("coverage, roles or ranking")
	}
	last := -1
	for _, name := range []string{"z", "a", "b", "c", "d"} {
		i := strings.Index(html, "<bdi>"+name+"</bdi>")
		if i <= last {
			t.Fatal("rank order", name)
		}
		last = i
	}
	data.Declarations = data.Declarations[:1]
	data.Declarations[0].Size.ContentBytes = 0
	out, err = Cargo(data)
	if err != nil || !bytes.Contains(out, []byte(">0 B</data>")) || bytes.Contains(out, []byte("<meter ")) {
		t.Fatal("zero treated as missing or invalid meter")
	}
}
