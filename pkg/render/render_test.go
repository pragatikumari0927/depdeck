package render

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"regexp"
	"testing"

	"github.com/pragatikumari0927/depdeck/pkg/stats"
	"github.com/pragatikumari0927/depdeck/pkg/types"
)

func render(t *testing.T, deps []types.Dependency) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := Render(deps, &buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestDeckUsesReadmeLogo(t *testing.T) {
	logo, err := os.ReadFile("../../docs/assets/depdeck-logo.svg")
	if err != nil {
		t.Fatal(err)
	}
	paths := regexp.MustCompile(`<path [^>]+/>`)
	want := paths.FindAll(logo, -1)
	cargo, err := Cargo(types.CargoInventory{})
	if err != nil {
		t.Fatal(err)
	}
	for name, page := range map[string][]byte{"npm": render(t, nil), "cargo": cargo} {
		mark := regexp.MustCompile(`(?s)<svg class="brand-mark"[^>]*>.*?</svg>`).Find(page)
		if !bytes.Contains(mark, []byte(`viewBox="0 0 128 128"`)) || len(want) == 0 ||
			!bytes.Equal(bytes.Join(paths.FindAll(mark, -1), nil), bytes.Join(want, nil)) {
			t.Errorf("%s masthead does not match the README logo", name)
		}
	}
}

func TestDeterminismSame(t *testing.T) {
	t.Parallel()
	deps := []types.Dependency{
		{Name: "zebra", Version: "1.0.0", Tag: types.TagDependencies},
		{Name: "apple", Version: "2.0.0", Tag: types.TagDevDependencies},
	}
	a := render(t, deps)
	b := render(t, deps)
	if !bytes.Equal(a, b) {
		t.Fatal("same slice produced different bytes")
	}
}

func TestSortTagTiebreaker(t *testing.T) {
	t.Parallel()
	opt := types.Dependency{Name: "dup", Version: "1.0.0", Tag: types.TagOptionalDependencies}
	prod := types.Dependency{Name: "dup", Version: "2.0.0", Tag: types.TagDependencies}
	fwd := render(t, []types.Dependency{opt, prod})
	rev := render(t, []types.Dependency{prod, opt})
	if !bytes.Equal(fwd, rev) {
		t.Fatal("same name different tag produced order-dependent bytes")
	}
	di := bytes.Index(fwd, []byte(`data-tag="dependencies"`))
	oi := bytes.Index(fwd, []byte(`data-tag="optionalDependencies"`))
	if di < 0 || oi < 0 || di > oi {
		t.Fatalf("tag order dependencies=%d optional=%d; want dependencies first", di, oi)
	}
}

func TestDeterminismShuffle(t *testing.T) {
	t.Parallel()
	zebra := types.Dependency{Name: "zebra", Version: "1.0.0", Tag: types.TagDependencies}
	apple := types.Dependency{Name: "apple", Version: "2.0.0", Tag: types.TagDevDependencies}
	fwd := render(t, []types.Dependency{zebra, apple})
	rev := render(t, []types.Dependency{apple, zebra})
	if !bytes.Equal(fwd, rev) {
		t.Fatal("shuffled slice produced different bytes")
	}
	ai := bytes.Index(fwd, []byte("apple"))
	zi := bytes.Index(fwd, []byte("zebra"))
	if ai < 0 || zi < 0 || ai > zi {
		t.Fatalf("apple index %d zebra index %d; want apple before zebra", ai, zi)
	}
	in := []types.Dependency{zebra, apple}
	_ = render(t, in)
	if in[0].Name != "zebra" || in[1].Name != "apple" {
		t.Fatal("Render mutated caller slice")
	}
}

func TestXSSName(t *testing.T) {
	t.Parallel()
	out := render(t, []types.Dependency{{
		Name:    "foo<script>&bar",
		Version: "1.0.0",
		Tag:     types.TagDependencies,
	}})
	if !bytes.Contains(out, []byte("foo&lt;script&gt;&amp;bar")) {
		t.Fatal("escaped name missing")
	}
	if bytes.Contains(out, []byte("foo<script>")) {
		t.Fatal("raw name payload present")
	}

	alert := render(t, []types.Dependency{{
		Name:    "<script>alert(1)</script>",
		Version: "1.0.0",
		Tag:     types.TagDependencies,
	}})
	if bytes.Contains(alert, []byte("<script>alert(1)</script>")) {
		t.Fatal("raw alert payload present")
	}
	if !bytes.Contains(alert, []byte("&lt;script&gt;alert(1)&lt;/script&gt;")) {
		t.Fatal("escaped alert name missing")
	}
}

func TestXSSFlavor(t *testing.T) {
	t.Parallel()
	out := render(t, []types.Dependency{{
		Name:       "safe",
		Version:    "1.0.0",
		Tag:        types.TagDependencies,
		FlavorText: "foo<script>&bar",
	}})
	if !bytes.Contains(out, []byte("foo&lt;script&gt;&amp;bar")) {
		t.Fatal("escaped flavor missing")
	}
	if bytes.Contains(out, []byte("foo<script>")) {
		t.Fatal("raw flavor payload present")
	}
}

func TestXSSMove(t *testing.T) {
	t.Parallel()
	out := render(t, []types.Dependency{{
		Name:        "safe",
		Version:     "1.0.0",
		Tag:         types.TagDependencies,
		SpecialMove: "foo<script>&bar",
	}})
	if !bytes.Contains(out, []byte("foo&lt;script&gt;&amp;bar")) {
		t.Fatal("escaped special move missing")
	}
	if bytes.Contains(out, []byte("foo<script>")) {
		t.Fatal("raw special move payload present")
	}
}

func TestEmpty(t *testing.T) {
	t.Parallel()
	for _, deps := range [][]types.Dependency{nil, {}} {
		var buf bytes.Buffer
		if err := Render(deps, &buf); err != nil {
			t.Fatal(err)
		}
		out := buf.Bytes()
		if !bytes.Contains(out, []byte("<!DOCTYPE html>")) {
			t.Fatal("missing doctype")
		}
		if bytes.Contains(out, []byte(`class="card`)) {
			t.Fatal("empty input emitted a card")
		}
	}
}

func TestDegraded(t *testing.T) {
	t.Parallel()
	out := render(t, []types.Dependency{{
		Name:    "left-behind",
		Version: "0.0.1",
		Tag:     types.TagOptionalDependencies,
		Errors:  []types.FetchError{{Source: "npm", Kind: types.FetchTimeout}},
	}})
	if !bytes.Contains(out, []byte("left-behind")) {
		t.Fatal("degraded card missing")
	}
	if !bytes.Contains(out, []byte("card--no-data")) {
		t.Fatal("missing card--no-data")
	}
	if !bytes.Contains(out, []byte("The registry took too long")) || bytes.Contains(out, []byte("timeout")) {
		t.Fatal("expected a plain-language notice without the raw error kind")
	}
}

func TestDownloadsShowsKnownZeroAndOmitsUnknown(t *testing.T) {
	t.Parallel()
	zero := 0
	known := render(t, []types.Dependency{{
		Name: "zero", Version: "1.0.0", Tag: types.TagDependencies, WeeklyDownloads: &zero,
	}})
	if !bytes.Contains(known, []byte("<dt>Weekly downloads</dt><dd>0</dd>")) {
		t.Fatalf("known zero downloads are not shown: %s", known)
	}
	unknown := render(t, []types.Dependency{{Name: "unknown", Version: "1.0.0", Tag: types.TagDependencies}})
	if !bytes.Contains(unknown, []byte("<dt>Weekly downloads</dt><dd class=\"unavailable\">Unavailable</dd>")) {
		t.Fatal("unknown downloads should show Unavailable")
	}
}

func TestCardRaritySeals(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		label     string
		seal      string
		downloads *int
		rarity    types.Rarity
	}{
		{"Common", "seal-common", new(0), types.RarityCommon},
		{"Rare", "seal-rare", new(1000), types.RarityRare},
		{"Epic", "seal-epic", new(5000), types.RarityEpic},
		{"Legendary", "seal-legendary", new(10000), types.RarityLegendary},
		{"Unknown", "seal-unknown", nil, ""},
	} {
		t.Run(tc.label, func(t *testing.T) {
			dep := types.Dependency{
				Name: "fixture", WeeklyDownloads: tc.downloads, Rarity: tc.rarity,
			}
			_, card, found := bytes.Cut(render(t, []types.Dependency{dep}), []byte(`<div class="deck">`))
			if !found {
				t.Fatal("missing Deck")
			}
			want := fmt.Sprintf(`<span class="rarity-label">%s</span><svg class="rarity-seal" viewBox="0 0 12 12" aria-hidden="true" focusable="false"><use href="#%s"></use></svg>`, tc.label, tc.seal)
			if !bytes.Contains(card, []byte(want)) {
				t.Fatalf("Card missing decorative %s seal and text label", tc.label)
			}
		})
	}
}

func TestPackageArtworkCatalogAndFallback(t *testing.T) {
	t.Parallel()
	deps := []types.Dependency{
		{Name: "vite", Tag: types.TagDependencies, WeeklyDownloads: new(12000), Rarity: types.RarityLegendary},
		{Name: "vite-plugin-vue", Tag: types.TagDependencies, WeeklyDownloads: new(12000), Rarity: types.RarityLegendary},
		{Name: "@vitejs/plugin-vue", Tag: types.TagDevDependencies, WeeklyDownloads: new(12000), Rarity: types.RarityLegendary},
		{Name: "@scope/vite", Tag: types.TagOptionalDependencies, WeeklyDownloads: new(12000), Rarity: types.RarityLegendary},
	}
	out := render(t, deps)
	if !bytes.Contains(out, []byte(`<symbol id="art-vite"`)) {
		t.Fatal("exact vite package did not include its curated symbol")
	}
	if got := bytes.Count(out, []byte(`data-artwork="vite"`)); got != 1 {
		t.Fatalf("curated Vite artwork cards = %d, want 1", got)
	}
	if got := bytes.Count(out, []byte(`data-artwork="generated"`)); got != 3 {
		t.Fatalf("fallback artwork cards = %d, want 3", got)
	}
	if bytes.Count(out, []byte(`href="#art-vite"`)) != 1 {
		t.Fatal("curated artwork should be referenced once by the exact package")
	}
	_, cards, found := bytes.Cut(out, []byte(`<div class="deck">`))
	if !found || bytes.Count(cards, []byte(`data-rarity="Legendary"`)) != len(deps) || bytes.Count(cards, []byte(`class="rarity-label">Legendary</span>`)) != len(deps) {
		t.Fatal("artwork changed or removed the independent Rarity label")
	}
	for _, name := range []string{"vite-plugin-vue", "@vitejs/plugin-vue", "@scope/vite"} {
		if !bytes.Contains(out, []byte(name)) {
			t.Errorf("package name %q missing from visible Card content", name)
		}
	}
	if bytes.Contains(out, []byte(`href="https://`)) || bytes.Contains(out, []byte(`<image`)) || bytes.Contains(out, []byte("url(http")) {
		t.Fatal("artwork introduced an external asset reference")
	}
}

func TestArtworkFallbackIsDeterministicAndEscapesNames(t *testing.T) {
	t.Parallel()
	deps := []types.Dependency{{
		Name: `@scope/<svg onload="alert(1)">`, Tag: types.TagDependencies,
		WeeklyDownloads: new(12), Rarity: types.RarityCommon,
	}}
	a := render(t, deps)
	b := render(t, deps)
	if !bytes.Equal(a, b) {
		t.Fatal("identical artwork input produced different HTML")
	}
	if bytes.Contains(a, []byte(`<svg onload="alert(1)">`)) || bytes.Contains(a, []byte(`</symbol><script>`)) || bytes.Contains(a, []byte(`id="art-fallback-<`)) {
		t.Fatal("hostile package name entered SVG markup")
	}
	if !bytes.Contains(a, []byte(`@scope/&lt;svg onload=&#34;alert(1)&#34;&gt;`)) {
		t.Fatal("hostile package name was not escaped in visible text")
	}
	if !bytes.Contains(a, []byte(`data-rarity="Common"`)) || !bytes.Contains(a, []byte(`rarity-label">Common</span>`)) {
		t.Fatal("generated fallback changed Rarity classification")
	}
}

func TestArtworkSymbolsAreOfflineAndShared(t *testing.T) {
	t.Parallel()
	deps := []types.Dependency{
		{Name: "vite", Tag: types.TagDependencies},
		{Name: "vite", Tag: types.TagDevDependencies},
		{Name: "react", Tag: types.TagDependencies},
		{Name: "react", Tag: types.TagOptionalDependencies},
	}
	out := render(t, deps)
	if got := bytes.Count(out, []byte(`<symbol id="art-vite"`)); got != 1 {
		t.Fatalf("Vite symbol definitions = %d, want one shared definition", got)
	}
	if got := bytes.Count(out, []byte(`<symbol id="art-fallback-`)); got != 1 {
		t.Fatalf("same fallback identity should be defined once, got %d definitions", got)
	}
	if got := bytes.Count(out, []byte(`class="package-art"`)); got != len(deps) {
		t.Fatalf("Card art references = %d, want %d", got, len(deps))
	}
	if !bytes.Contains(out, []byte(`class="package-art" data-artwork="generated" viewBox="0 0 16 16" aria-hidden="true" focusable="false"`)) {
		t.Fatal("package art should be decorative and use the compact shared view")
	}
	for _, forbidden := range []string{`<image`, `href="https://`, `src="https://`, `@import`, `url(https://`} {
		if bytes.Contains(out, []byte(forbidden)) {
			t.Errorf("offline Deck contains external asset marker %q", forbidden)
		}
	}
}

func TestArchiveNotices(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		kind        types.FetchKind
		title       string
		explanation string
		nextStep    string
	}{
		{types.FetchNotFound, "Registry data not found", "npm did not return a required record for this Card. The package, a compatible version, or its download count may be missing.", "Check the package name and declared version, or try another scan later."},
		{types.FetchNetwork, "The npm request failed", "Depdeck could not complete the request to npm.", "Check your connection or try again later."},
		{types.FetchTimeout, "The registry took too long", "npm did not respond in time.", "Try another scan."},
		{types.FetchRateLimit, "The registry needs a moment", "npm is limiting requests.", "Wait a moment before scanning again."},
		{types.FetchParse, "The record could not be read", "Depdeck could not read the registry response or interpret the declared version.", "Check the declared version, then run a new scan."},
		{`raw-unknown-kind"><script>unknown-kind</script>`, "Registry details unavailable", "Depdeck could not verify the registry details for this Card.", "Try another scan later."},
	} {
		t.Run(string(tc.kind), func(t *testing.T) {
			fetch := types.FetchError{
				Source: "private-host",
				Kind:   tc.kind,
				Detail: `Get "https://private.example": open C:\private\registry-token.json <script>raw-detail</script>`,
			}
			deps := []types.Dependency{{
				Name: "@scope/a-very-long-package-name", Version: "^1.0.0", Tag: types.TagDevDependencies,
				Errors: []types.FetchError{fetch, fetch},
			}}
			out := render(t, deps)
			if !bytes.Equal(out, render(t, deps)) {
				t.Fatal("repeated render changed the HTML")
			}
			notice := regexp.MustCompile(`(?s)<div class="notice" role="note" aria-label="Archive Notice">.*?</h4>\s*<p>.*?</p>`).Find(out)
			for _, want := range []string{
				`<span class="notice-crest" aria-hidden="true">!</span>`,
				"<h4>" + tc.title + "</h4>", "<p>" + tc.explanation + " " + tc.nextStep + "</p>",
			} {
				if !bytes.Contains(notice, []byte(want)) {
					t.Errorf("notice missing %q", want)
				}
			}
			if bytes.Count(out, []byte(`class="notice"`)) != 1 {
				t.Fatal("duplicate fetch errors should produce one notice")
			}
			for _, want := range []string{`data-rarity="Unknown"`, "Unavailable</dd>", "@scope/a-very-long-package-name"} {
				if !bytes.Contains(out, []byte(want)) {
					t.Errorf("degraded Card missing %q", want)
				}
			}
			for _, forbidden := range []string{
				"raw-detail", "private-host", "private.example", "registry-token.json", "unknown-kind",
				">" + string(tc.kind) + "<", "<button", "role=\"alert\"",
			} {
				haystack := out
				if forbidden == "<button" {
					haystack = notice
				}
				if bytes.Contains(haystack, []byte(forbidden)) {
					t.Errorf("unexpected %q in output", forbidden)
				}
			}
			if deps[0].Errors[0] != fetch {
				t.Fatal("renderer changed the structured fetch error")
			}
		})
	}
}

func TestDistinctArchiveNotices(t *testing.T) {
	t.Parallel()
	out := render(t, []types.Dependency{{Name: "fixture", Errors: []types.FetchError{
		{Kind: types.FetchTimeout},
		{Kind: types.FetchNetwork},
		{Kind: types.FetchTimeout},
	}}})
	first := bytes.Index(out, []byte("<h4>The registry took too long</h4>"))
	second := bytes.Index(out, []byte("<h4>The npm request failed</h4>"))
	if bytes.Count(out, []byte(`class="notice"`)) != 2 || first < 0 || second <= first {
		t.Fatal("expected one note per distinct issue, in first-seen order")
	}
}

func TestCardStatsAndFlavor(t *testing.T) {
	t.Parallel()
	dep := types.Dependency{
		Name: "zero", Version: "^1.0.0", Tag: types.TagDependencies, WeeklyDownloads: new(0),
		Rarity: types.RarityCommon, Chaos: new(0.0), LastPublish: "2026-03-13T00:00:00Z",
		License: "MIT", FlavorText: "A fixture caption.", SpecialMove: "Fixture Move",
	}
	out := render(t, []types.Dependency{dep})
	for _, want := range []string{
		"<dt>Chaos</dt><dd>0</dd>", "<dt>Assessed version published</dt><dd>13 Mar 2026</dd>", "<dt>License</dt><dd>MIT</dd>",
		"npm recorded zero downloads", "Fixture Move", "A fixture caption.",
	} {
		if !bytes.Contains(out, []byte(want)) {
			t.Errorf("missing %q", want)
		}
	}
	if bytes.Contains(out, []byte("Archive Notice")) {
		t.Fatal("complete record showed a notice")
	}
	dep.License = ""
	out = render(t, []types.Dependency{dep})
	if !bytes.Contains(out, []byte("Some details are unavailable")) {
		t.Fatal("missing notice for incomplete statistics")
	}
}

func TestRarityAtlas(t *testing.T) {
	t.Parallel()
	fixtures := []struct {
		name        string
		seal        string
		downloads   string
		explanation string
	}{
		{"Legendary", "seal-legendary", "10,000 or more", "Highest weekly download band."},
		{"Epic", "seal-epic", "5,000 to 9,999", "Second-highest weekly download band."},
		{"Rare", "seal-rare", "1,000 to 4,999", "Middle weekly download band."},
		{"Common", "seal-common", "Fewer than 1,000 (known count)", "Includes verified zero downloads."},
		{"Unknown", "seal-unknown", "No verified rank", "Download data is unavailable or unverified."},
	}
	downloads := []int{0, 999, 1000, 4999, 5000, 9999, 10000}
	tags := []types.Tag{types.TagDependencies, types.TagDevDependencies, types.TagOptionalDependencies}
	deps := make([]types.Dependency, 0, len(downloads)+4)
	for i := range downloads {
		deps = append(deps, types.Dependency{
			Name: fmt.Sprintf("fixture-%d", i), Tag: tags[i%len(tags)],
			WeeklyDownloads: &downloads[i], Rarity: stats.Rarity(downloads[i]),
		})
	}
	deps = append(deps,
		types.Dependency{Name: "unverified", Tag: types.TagOptionalDependencies},
		types.Dependency{Name: "missing-count", Rarity: types.RarityCommon},
		types.Dependency{Name: "failed", Rarity: types.RarityCommon, WeeklyDownloads: &downloads[0],
			Errors: []types.FetchError{{Kind: types.FetchTimeout}}},
		types.Dependency{Name: "hostile-tier", Rarity: types.Rarity(`"><script>alert(1)</script>`), WeeklyDownloads: &downloads[0]},
	)

	for _, tc := range []struct {
		name   string
		deps   []types.Dependency
		counts [5]int
	}{
		{"empty", nil, [5]int{}},
		{"one known zero", deps[:1], [5]int{0, 0, 0, 1, 0}},
		{"mixed", deps, [5]int{1, 2, 2, 2, 4}},
		{"all unknown", deps[len(downloads):], [5]int{0, 0, 0, 0, 4}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := render(t, tc.deps)
			if !bytes.Equal(out, render(t, tc.deps)) {
				t.Fatal("same collection produced different HTML")
			}
			atlas := regexp.MustCompile(`(?s)<section class="rarity-atlas panel".*?</section>`).Find(out)
			if !bytes.Contains(atlas, []byte("Counts cover all Cards in the Deck")) {
				t.Fatal("missing full-Deck count explanation")
			}
			if bytes.Count(atlas, []byte(`class="atlas-row"`)) != len(fixtures) {
				t.Fatal("expected five Atlas rows")
			}
			summary := regexp.MustCompile(`(?s)<dl class="summary">.*?</dl>`).Find(out)
			lastRow := -1
			for i, want := range fixtures {
				count := tc.counts[i]
				if !bytes.Contains(summary, []byte(fmt.Sprintf("<dt>%s</dt><dd>%d</dd>", want.name, count))) {
					t.Errorf("summary missing %s count %d", want.name, count)
				}
				row := regexp.MustCompile(`(?s)<li class="atlas-row" data-rarity="` + want.name + `">.*?</li>`).Find(atlas)
				index := bytes.Index(atlas, row)
				if len(row) == 0 || index <= lastRow {
					t.Fatalf("missing or out-of-order Atlas row for %s", want.name)
				}
				lastRow = index
				label := "Cards"
				if count == 1 {
					label = "Card"
				}
				for _, text := range []string{want.downloads, want.explanation, fmt.Sprintf(">%d %s</span>", count, label), `href="#` + want.seal + `"`} {
					if !bytes.Contains(row, []byte(text)) {
						t.Errorf("%s Atlas row missing %q", want.name, text)
					}
				}
				if got := bytes.Count(out, []byte(`<symbol id="`+want.seal+`"`)); got != 1 {
					t.Errorf("%s symbol definitions = %d, want 1", want.name, got)
				}
				if got := bytes.Count(out, []byte(`href="#`+want.seal+`"`)); got != count+1 {
					t.Errorf("%s references = %d, want %d for the Card seals and Atlas", want.name, got, count+1)
				}
			}
			if bytes.Contains(out, []byte("alert(1)")) {
				t.Fatal("unrecognized Rarity leaked into rendered markup")
			}
		})
	}
}

func TestWriteError(t *testing.T) {
	t.Parallel()
	err := Render([]types.Dependency{{Name: "x", Version: "1", Tag: types.TagDependencies}}, errWriter{err: io.ErrClosedPipe})
	if err != io.ErrClosedPipe {
		t.Fatalf("err=%v want %v", err, io.ErrClosedPipe)
	}
}

func TestNoGeneratedAt(t *testing.T) {
	t.Parallel()
	out := render(t, []types.Dependency{{Name: "x", Version: "1", Tag: types.TagDependencies}})
	if bytes.Contains(out, []byte("generated_at")) {
		t.Fatal("generated_at in HTML")
	}
}

type errWriter struct {
	err error
}

func (w errWriter) Write([]byte) (int, error) {
	return 0, w.err
}

func TestPackageSize(t *testing.T) {
	for _, tc := range []struct {
		size int64
		want string
	}{
		{0, "0 B"}, {1023, "1023 B"}, {1024, "1 KiB"}, {1536, "1.5 KiB"},
		{1 << 20, "1 MiB"}, {1 << 30, "1 GiB"}, {1 << 40, "1 TiB"}, {1<<53 - 1, "8 PiB"},
	} {
		card := deckCard{Dependency: types.Dependency{UnpackedSizeBytes: &tc.size}}
		if got := card.PackageSize(); got != tc.want {
			t.Errorf("%d bytes: got %q, want %q", tc.size, got, tc.want)
		}
	}
}

func TestPackageWeight(t *testing.T) {
	deps := []types.Dependency{
		{Name: "tiny", UnpackedSizeBytes: new(int64(0))},
		{Name: "z", UnpackedSizeBytes: new(int64(1025))},
		{Name: "absent"},
		{Name: "failed", UnpackedSizeBytes: new(int64(2048)), Errors: []types.FetchError{{Kind: types.FetchTimeout}}},
		{Name: "b", UnpackedSizeBytes: new(int64(1024))},
		{Name: "a", UnpackedSizeBytes: new(int64(1024))},
		{Name: "<x>", UnpackedSizeBytes: new(int64(1<<53 - 1))},
		{Name: "medium", UnpackedSizeBytes: new(int64(500))},
	}
	html := render(t, deps)
	if !bytes.Contains(html, []byte("6 of 8 known · 2 unavailable")) {
		t.Fatal("expected coverage of the whole roster including zero")
	}
	rows := regexp.MustCompile(`<bdi>(.*?)</bdi>`).FindAllSubmatch(html, -1)
	want := []string{"&lt;x&gt;", "z", "a", "b", "medium"}
	if len(rows) != len(want) {
		t.Fatalf("got %d ranked packages, want five", len(rows))
	}
	for i, name := range want {
		if string(rows[i][1]) != name {
			t.Errorf("rank %d = %s, want %s", i+1, rows[i][1], name)
		}
	}
	if bytes.Contains(html, []byte("<dd>2 KiB</dd>")) {
		t.Fatal("degraded Card displayed a stale size")
	}
	if deps[0].Name != "tiny" || deps[3].UnpackedSizeBytes == nil || !bytes.Equal(html, render(t, deps)) {
		t.Fatal("ranking changed input or repeated output")
	}
}

func TestPackageWeightCoverage(t *testing.T) {
	for _, tc := range []struct {
		deps []types.Dependency
		want string
	}{
		{nil, "No direct packages to compare."},
		{[]types.Dependency{{Name: "unknown"}}, "No unpacked sizes reported."},
		{[]types.Dependency{{Name: "empty", UnpackedSizeBytes: new(int64(0))}}, `<data value="0">0 B</data>`},
	} {
		if !bytes.Contains(render(t, tc.deps), []byte(tc.want)) {
			t.Errorf("missing %q", tc.want)
		}
	}
}

func deck47() []types.Dependency {
	deps := make([]types.Dependency, 47)
	downloads := []int{0, 1000, 5000, 10000}
	for i := range deps {
		weekly := &downloads[i%len(downloads)]
		deps[i] = types.Dependency{
			Name:    fmt.Sprintf("@fixture/package-%d-long-enough-to-wrap-on-mobile", i),
			Version: "^1.0.0", Tag: types.TagDependencies,
			WeeklyDownloads: weekly, Rarity: stats.Rarity(*weekly),
			UnpackedSizeBytes: new(int64(i * 13579)),
			License:           "Apache-2.0", LastPublish: "2026-03-13T00:00:00Z",
			FlavorText:  "A dependable entry in the collection, with room to grow.",
			SpecialMove: "Dependency Cascade",
		}
		if i%5 == 0 {
			deps[i] = types.Dependency{
				Name: deps[i].Name, Version: deps[i].Version, Tag: types.TagOptionalDependencies,
				Errors: []types.FetchError{{Kind: types.FetchNotFound}},
			}
		}
	}
	return deps
}

func BenchmarkRender47(b *testing.B) {
	deps := deck47()
	b.ReportAllocs()
	for b.Loop() {
		if err := Render(deps, io.Discard); err != nil {
			b.Fatal(err)
		}
	}
}

func TestDeckSizeFor47Cards(t *testing.T) {
	var out bytes.Buffer
	if err := Render(deck47(), &out); err != nil {
		t.Fatal(err)
	}
	t.Logf("47-card Deck: %d uncompressed bytes", out.Len())
	if out.Len() >= 150_000 {
		t.Fatalf("47-card Deck is %d bytes", out.Len())
	}
}
