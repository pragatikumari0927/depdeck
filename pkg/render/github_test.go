package render

import (
	"bytes"
	"strings"
	"testing"

	"github.com/pragatikumari0927/depdeck/pkg/types"
)

func TestGitHubRowEscapesAndSeparatesFailure(t *testing.T) {
	zero := 0
	chaos := 0.0
	d := types.Dependency{Name: "fixture", LastPublish: "2026-01-01T00:00:00Z", License: "MIT", Chaos: &chaos,
		WeeklyDownloads: &zero, Rarity: types.RarityCommon, GitHub: &types.GitHub{Repository: "<script>bad()</script>", Error: &types.FetchError{Source: "github", Kind: types.FetchNetwork, Detail: "never echo"}}}
	var b bytes.Buffer
	if err := Render([]types.Dependency{d}, &b); err != nil {
		t.Fatal(err)
	}
	html := b.String()
	if !strings.Contains(html, "&lt;script&gt;bad()&lt;/script&gt;") || !strings.Contains(html, "Stars unavailable") || strings.Contains(html, "never echo") || strings.Contains(html, "<script>bad()") || strings.Contains(html, "Archive Notice") {
		t.Fatal("unsafe or misleading repository row")
	}
}

// The optional row must not introduce even an empty line in npm-only Decks.
func TestGitHubAbsentPreservesStatsBoundary(t *testing.T) {
	var b bytes.Buffer
	if err := Render([]types.Dependency{{Name: "fixture", UnpackedSizeBytes: new(int64(0))}}, &b); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.ReplaceAll(b.String(), "\r\n", "\n"), "Package size (unpacked)</dt><dd>0 B</dd></div>\n  </dl>") {
		t.Fatal("GitHub opt-in changed the default Card markup")
	}
}
