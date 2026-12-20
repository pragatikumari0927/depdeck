package render

import (
	"bytes"
	"errors"
	"sort"

	"github.com/pragatikumari0927/depdeck/pkg/types"
)

type crateWeight struct {
	Package, Version, Content, Archive string
	Bytes                              int64
}

type cargoView struct {
	Weights            bool
	Ranked             []crateWeight
	Verified, Known    int
	Max                int64
	Package            types.CargoPackage
	Cards              []cargoCard
	Normal, Dev, Build int
}

type cargoCard struct {
	types.CargoDeclaration
	Content, Archive                                 string
	ArtworkID, RoleLabel, SourceLabel, OptionalLabel string
}

// Cargo renders the same offline shell and role filters without npm metrics.
// Complete and bound the document before either transport writes any bytes.
func Cargo(data types.CargoInventory) ([]byte, error) {
	return Options{}.Cargo(data)
}

// Cargo renders the Cargo inventory with an optional display label.
func (opt Options) Cargo(data types.CargoInventory) ([]byte, error) {
	deck := newDeckBuilder()
	deck.view.ProjectLabel = opt.ProjectLabel
	seen := make(map[string]bool)
	view := &cargoView{Package: data.Package, Weights: data.WeightsRequested}
	deck.view.Cargo = view
	for _, d := range data.Declarations {
		// Namespace the generated art so a crate named vite never gets the npm logo.
		art, symbol := artworkFor("cargo:" + d.Package)
		deck.includeArtwork(symbol)
		card := cargoCard{CargoDeclaration: d, ArtworkID: art.ID, OptionalLabel: "Inherited"}
		if d.Optional != nil {
			card.OptionalLabel = "No"
			if *d.Optional {
				card.OptionalLabel = "Yes"
			}
		}
		switch d.Role {
		case "normal":
			card.RoleLabel = "Runtime"
			view.Normal++
		case "dev":
			card.RoleLabel = "Development"
			view.Dev++
		case "build":
			card.RoleLabel = "Build"
			view.Build++
		}
		switch d.SourceKind {
		case "registry":
			card.SourceLabel = "Default registry"
		case "alternate_registry":
			card.SourceLabel = "Alternate registry"
		case "workspace":
			card.SourceLabel = "Workspace inheritance"
		case "path":
			card.SourceLabel = "Local path"
		case "git":
			card.SourceLabel = "Git"
		}
		if view.Weights && d.Size != nil {
			view.Known++
			card.Content, card.Archive = formatSize(d.Size.ContentBytes), formatSize(d.Size.ArchiveBytes)
			key := d.Package + "@" + d.LockedVersion
			if !seen[key] {
				seen[key] = true
				view.Ranked = append(view.Ranked, crateWeight{d.Package, d.LockedVersion, card.Content, card.Archive, d.Size.ContentBytes})
			}
		}
		view.Cards = append(view.Cards, card)
	}
	view.Verified = len(view.Ranked)
	if view.Verified > 0 {
		sort.Slice(view.Ranked, func(i, j int) bool {
			a, b := view.Ranked[i], view.Ranked[j]
			if a.Bytes != b.Bytes {
				return a.Bytes > b.Bytes
			}
			if a.Package != b.Package {
				return a.Package < b.Package
			}
			return a.Version < b.Version
		})
		view.Max = view.Ranked[0].Bytes
		view.Ranked = view.Ranked[:min(5, view.Verified)]
	}
	var html cargoHTML
	if err := deckTpl.Execute(&html, deck.view); err != nil {
		return nil, err
	}
	return html.buf.Bytes(), nil
}

type cargoHTML struct{ buf bytes.Buffer }

func (b *cargoHTML) Write(p []byte) (int, error) {
	if len(p) > (2<<20)-b.buf.Len() {
		return 0, errors.New("rendered Cargo Deck exceeds 2 MiB")
	}
	return b.buf.Write(p)
}
