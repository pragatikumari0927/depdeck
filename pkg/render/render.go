// Package render builds the self-contained HTML dependency Deck.
package render

import (
	_ "embed"
	"html/template"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/pragatikumari0927/depdeck/pkg/types"
)

//go:embed templates/deck.html
var deckHTML string

var deckTpl = template.Must(template.New("deck").Funcs(template.FuncMap{"peerStatus": peerStatus}).Parse(deckHTML))

type rarityTier struct {
	Label       string
	Seal        string
	Downloads   string
	Explanation string
}

// The labels describe the existing assessment thresholds from ADR-0009.
var rarityTiers = [...]rarityTier{
	{string(types.RarityLegendary), "seal-legendary", "10,000 or more", "Highest weekly download band."},
	{string(types.RarityEpic), "seal-epic", "5,000 to 9,999", "Second-highest weekly download band."},
	{string(types.RarityRare), "seal-rare", "1,000 to 4,999", "Middle weekly download band."},
	{string(types.RarityCommon), "seal-common", "Fewer than 1,000 (known count)", "Includes verified zero downloads."},
	{"Unknown", "seal-unknown", "No verified rank", "Download data is unavailable or unverified."},
}

type atlasRow struct {
	rarityTier
	Count int
}

type deckCard struct {
	types.Dependency
	Tier           rarityTier
	ArtworkID      string
	ArtworkKind    string
	ArtworkViewBox string
	TagLabel       string
	Published      string
	Journal        [2]string
	Notices        []archiveNotice
	LocalPath      string
	Grouped        bool
}

func (c deckCard) PackageSize() string {
	if c.UnpackedSizeBytes == nil {
		return "Unavailable"
	}
	return formatSize(*c.UnpackedSizeBytes)
}

func formatSize(n int64) string {
	size := float64(n)
	units := [...]string{"B", "KiB", "MiB", "GiB", "TiB", "PiB"}
	i := 0
	for size >= 1024 && i < len(units)-1 {
		size /= 1024
		i++
	}
	return strings.TrimSuffix(strconv.FormatFloat(size, 'f', 1, 64), ".0") + " " + units[i]
}

type sectionView struct {
	ID    string
	Path  string
	Name  string
	Cards []deckCard
}

// Options contains presentation fields only.
type Options struct{ ProjectLabel string }

// ValidLabel bounds untrusted display text. No label is inferred from a path.
func ValidLabel(s string) bool {
	return len(s) <= 256 && utf8.ValidString(s) && strings.TrimSpace(s) != "" && strings.IndexFunc(s, unicode.IsControl) < 0
}

type deckView struct {
	ProjectLabel   string
	Cargo          *cargoView
	Additional     *types.Appendix
	WorkspaceTitle string
	Sections       []sectionView
	Cards          []deckCard
	ArtworkSymbols []artworkSymbol
	Atlas          [len(rarityTiers)]atlasRow
	Unknown        int
	TagCount       int
	Weight         packageWeight
}

func rarityIndex(dep types.Dependency) int {
	unknown := len(rarityTiers) - 1
	if dep.WeeklyDownloads != nil && len(dep.Errors) == 0 {
		for i, tier := range rarityTiers[:unknown] {
			if tier.Label == string(dep.Rarity) {
				return i
			}
		}
	}
	return unknown
}

func tagLabel(tag types.Tag) string {
	switch tag {
	case types.TagDependencies:
		return "Runtime"
	case types.TagDevDependencies:
		return "Development"
	case types.TagOptionalDependencies:
		return "Optional"
	default:
		return ""
	}
}

func makeCard(dep types.Dependency, tier rarityTier) deckCard {
	// Degraded Cards cannot contribute a size to either view (ADR-0028).
	if len(dep.Errors) != 0 {
		dep.UnpackedSizeBytes = nil
	}
	card := deckCard{Dependency: dep, Tier: tier, TagLabel: tagLabel(dep.Tag), Published: dep.LastPublish}
	var journalDate string
	if published, err := time.Parse(time.RFC3339, dep.LastPublish); err == nil {
		journalDate = published.UTC().Format("02 Jan 2006")
		card.Published = journalDate
	}
	card.Journal = fieldJournal(dep, tier.Label, card.TagLabel, journalDate)
	card.Notices = archiveNotices(dep, tier.Label == "Unknown")
	return card
}

type packageWeight struct {
	Largest            []*deckCard
	Known, Unavailable int
	Max                int64
}

// The stable sort keeps equal sizes in the Cards' existing name order.
// Sort pointers separately so the Deck itself stays in name order.
func rankPackages(cards []deckCard) packageWeight {
	known := make([]*deckCard, 0, len(cards))
	for i := range cards {
		if cards[i].UnpackedSizeBytes != nil {
			known = append(known, &cards[i])
		}
	}
	sort.SliceStable(known, func(i, j int) bool {
		return *known[i].UnpackedSizeBytes > *known[j].UnpackedSizeBytes
	})
	weight := packageWeight{
		Largest:     known[:min(5, len(known))],
		Known:       len(known),
		Unavailable: len(cards) - len(known),
	}
	if len(known) != 0 {
		weight.Max = *known[0].UnpackedSizeBytes
	}
	return weight
}

// Render writes deterministic, escaped Deck HTML to w.
func Render(deps []types.Dependency, w io.Writer) error {
	return Options{}.Render(deps, w)
}

// Render writes a root npm Deck with an optional display label.
func (opt Options) Render(deps []types.Dependency, w io.Writer) error {
	return opt.Deck(types.DeckData{Dependencies: deps}, w)
}

// Deck renders an npm roster and its optional declaration appendix.
func (opt Options) Deck(data types.DeckData, w io.Writer) error {
	deps := data.Dependencies
	deck := newDeckBuilder()
	deck.view.ProjectLabel = opt.ProjectLabel
	deck.view.Cards = make([]deckCard, 0, len(deps))
	deck.addCards(cardEntries(deps), false)
	deck.view.Weight = rankPackages(deck.view.Cards)
	deck.view.Additional = data.Additional
	if data.Additional == nil {
		return deckTpl.Execute(w, deck.view)
	}
	// Don't emit a partial page to stdout if the opt-in Deck exceeds its budget.
	var out appendixHTML
	if err := deckTpl.Execute(&out, deck.view); err != nil {
		return err
	}
	_, err := out.buf.WriteTo(w)
	return err
}

// Workspace writes one Deck with an ordered section per workspace roster.
func Workspace(data types.WorkspaceDeckData, w io.Writer) error {
	return Options{}.Workspace(data, w)
}

// Workspace writes a workspace Deck with an optional display label.
func (opt Options) Workspace(data types.WorkspaceDeckData, w io.Writer) error {
	deck := newDeckBuilder()
	deck.view.ProjectLabel = opt.ProjectLabel
	deck.view.WorkspaceTitle = "npm Workspace Deck"
	for i, section := range data.Workspaces {
		if section.Path == "." && section.Name != "" {
			deck.view.WorkspaceTitle = section.Name
		}
		entries := cardEntries(section.Dependencies)
		for _, local := range section.LocalReferences {
			entries = append(entries, cardEntry{
				Dependency: types.Dependency{Name: local.Name, Version: local.Version, Tag: local.Tag},
				localPath:  local.WorkspacePath,
			})
		}
		start := len(deck.view.Cards)
		deck.addCards(entries, true)
		deck.view.Sections = append(deck.view.Sections, sectionView{
			ID: "workspace-section-" + strconv.Itoa(i+1), Path: section.Path, Name: section.Name,
			Cards: deck.view.Cards[start:],
		})
	}
	return deckTpl.Execute(w, deck.view)
}

type cardEntry struct {
	types.Dependency
	localPath string
}

func cardEntries(deps []types.Dependency) []cardEntry {
	entries := make([]cardEntry, len(deps))
	for i, dep := range deps {
		entries[i].Dependency = dep
	}
	return entries
}

type deckBuilder struct {
	view        deckView
	tags        map[types.Tag]struct{}
	seenArtwork map[string]struct{}
}

func newDeckBuilder() deckBuilder {
	deck := deckBuilder{tags: make(map[types.Tag]struct{}), seenArtwork: make(map[string]struct{})}
	for i, tier := range rarityTiers {
		deck.view.Atlas[i].rarityTier = tier
	}
	return deck
}

func (d *deckBuilder) addCards(entries []cardEntry, grouped bool) {
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].Name != entries[j].Name {
			return entries[i].Name < entries[j].Name
		}
		return entries[i].Tag < entries[j].Tag
	})
	for _, entry := range entries {
		dep := entry.Dependency
		tier := rarityIndex(dep)
		d.view.Atlas[tier].Count++
		card := makeCard(dep, rarityTiers[tier])
		card.LocalPath = entry.localPath
		card.Grouped = grouped
		art, symbol := artworkFor(dep.Name)
		card.ArtworkID = art.ID
		card.ArtworkKind = art.Kind
		card.ArtworkViewBox = symbol.ViewBox
		d.includeArtwork(symbol)
		d.view.Cards = append(d.view.Cards, card)
		if card.TagLabel != "" {
			d.tags[dep.Tag] = struct{}{}
		}
		if card.Tier.Label == "Unknown" {
			d.view.Unknown++
		}
	}
	d.view.TagCount = len(d.tags)
}

func (d *deckBuilder) includeArtwork(symbol artworkSymbol) {
	if _, exists := d.seenArtwork[symbol.ID]; !exists {
		d.seenArtwork[symbol.ID] = struct{}{}
		d.view.ArtworkSymbols = append(d.view.ArtworkSymbols, symbol)
	}
}
