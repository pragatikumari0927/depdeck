// Command browser-fixture writes a deterministic, offline Pixel Archive Deck
// for browser regression tests.
package main

import (
	"os"

	"github.com/pragatikumari0927/depdeck/pkg/render"
	"github.com/pragatikumari0927/depdeck/pkg/types"
)

func main() {
	deps := []types.Dependency{
		{
			Name: "runtime-legendary", Version: "^3.0.0", Tag: types.TagDependencies,
			UnpackedSizeBytes: new(int64(245760)),
			WeeklyDownloads:   intPtr(18000), Rarity: types.RarityLegendary,
			Chaos: floatPtr(0.0), LastPublish: "2026-10-01T00:00:00Z", License: "MIT",
			FlavorText: "A sample runtime Card with verified fixture facts.", SpecialMove: "Fixture Star",
		},
		{
			Name: "vite", Version: "~7.0.0", Tag: types.TagDependencies,
			UnpackedSizeBytes: new(int64(0)),
			WeeklyDownloads:   intPtr(42), Rarity: types.RarityCommon,
			Chaos: floatPtr(0.6), LastPublish: "2025-09-12T00:00:00Z", License: "ISC",
			FlavorText: "A sample Card from the Runtime group.", SpecialMove: "Small Step",
		},
		{
			Name: "<script>alert('fixture')</script>", Version: "<img src=x onerror=alert(1)>", Tag: types.TagDependencies,
			Errors: []types.FetchError{{Source: "npm", Kind: types.FetchNetwork}},
		},
		{
			Name: "development-epic", Version: "^2.0.0", Tag: types.TagDevDependencies,
			WeeklyDownloads: intPtr(7200), Rarity: types.RarityEpic,
			Chaos: floatPtr(0.0), LastPublish: "2026-11-01T00:00:00Z", License: "MIT",
			FlavorText: "A sample Card from the Development group.", SpecialMove: "Build Spark",
		},
		{
			Name: "development-unknown", Version: "^1.0.0", Tag: types.TagDevDependencies,
			Errors: []types.FetchError{{Source: "npm", Kind: types.FetchTimeout}},
		},
		{
			Name: "optional-rare", Version: "^4.0.0", Tag: types.TagOptionalDependencies,
			UnpackedSizeBytes: new(int64(524288)),
			WeeklyDownloads:   intPtr(2400), Rarity: types.RarityRare,
			Chaos: floatPtr(0.6), LastPublish: "2025-05-08T00:00:00Z", License: "BSD-2-Clause",
			FlavorText: "A sample Card from the Optional group.", SpecialMove: "Side Quest",
		},
		{
			Name: "optional-unknown", Version: "^1.0.0", Tag: types.TagOptionalDependencies,
			Errors: []types.FetchError{{Source: "npm", Kind: types.FetchNotFound}},
		},
	}
	if err := renderFixture(deps); err != nil {
		_, _ = os.Stderr.WriteString("render browser fixture: " + err.Error() + "\n")
		os.Exit(1)
	}
}

func renderFixture(deps []types.Dependency) error {
	if len(os.Args) == 2 && (os.Args[1] == "--cargo" || os.Args[1] == "--cargo-weights") {
		return renderCargoFixture(os.Args[1] == "--cargo-weights")
	}
	if len(os.Args) == 2 && os.Args[1] == "--workspaces" {
		// Exercise the opt-in rows without making the fixture contact either service.
		deps[0].GitHub = &types.GitHub{Repository: "fixture/zero", Stars: new(int64(0))}
		deps[1].GitHub = &types.GitHub{Repository: "fixture/offline", Error: &types.FetchError{Source: "github", Kind: types.FetchNetwork}}
		return render.Workspace(types.WorkspaceDeckData{Workspaces: []types.WorkspaceSection{
			{Path: ".", Name: "sample-archive", Dependencies: []types.Dependency{deps[0], deps[4], deps[5]}},
			{Path: "packages/development", Name: "development", Dependencies: []types.Dependency{deps[1], deps[3]}},
			{
				Path: "packages/optional-unknown", Name: "optional-unknown", Dependencies: []types.Dependency{deps[2]},
				LocalReferences: []types.LocalReference{{Name: deps[6].Name, Version: "file:.", Tag: deps[6].Tag, WorkspacePath: "packages/optional-unknown"}},
			},
		}}, os.Stdout)
	}
	if len(os.Args) == 2 && os.Args[1] == "--appendix" {
		return render.Options{}.Deck(types.DeckData{Dependencies: deps, Additional: &types.Appendix{
			Coverage: map[string]string{"peer": "complete", "bundled": "partial"},
			Entries: []types.Declaration{
				{Kind: "peer", Name: "@demo/host", DeclaredVersion: "^2", Optional: new(true), Source: "package.json"},
				{Kind: "peer", Name: "vite", DeclaredVersion: "<img src=x onerror=alert(2)>", Optional: new(false), Source: "package.json"},
				{Kind: "bundled", Name: "a-bundled-dependency-with-a-long-name-for-narrow-screens", Source: "package.json"},
			},
			Warnings: []string{"Some bundled names have no usable direct declaration."},
		}}, os.Stdout)
	}
	return render.Render(deps, os.Stdout)
}

// Exercise the renderer with synthetic measurements, without reading a Cargo
// cache. The same crate appears under two local names in different roles.
func renderCargoFixture(weights bool) error {
	cards := []types.CargoDeclaration{
		{Name: "<script>alert('fixture')</script>", Package: "example", Role: "normal",
			Requirement: "<img src=x onerror=alert(1)>", SourceKind: "git"},
		{Name: "codec", Package: "serde", Role: "normal", Requirement: "=1.0.0", SourceKind: "registry", Optional: new(true)},
		{Name: "vite", Package: "vite", Role: "normal", Requirement: "=2.0.0", SourceKind: "registry"},
		{Name: "local-tests", Package: "local-tests", Role: "dev", SourceKind: "path"},
		{Name: "test-utils", Package: "test-utils", Role: "dev", Target: "cfg(unix)", SourceKind: "workspace"},
		{Name: "build-codec", Package: "serde", Role: "build", Requirement: "=1.0.0", SourceKind: "registry"},
		{Name: "generator", Package: "a-very-long-renamed-build-dependency-for-narrow-screens",
			Role: "build", Target: "cfg(windows)", SourceKind: "alternate_registry"},
	}
	for i := range cards {
		card := &cards[i]
		if card.Optional == nil && card.SourceKind != "workspace" {
			card.Optional = new(false)
		}
		card.SizeStatus = "not_requested"
		if !weights {
			continue
		}
		switch card.Package {
		case "serde":
			card.LockedVersion = "1.0.0"
			card.Size = &types.CargoSize{ContentBytes: 245760, ArchiveBytes: 65536}
		case "vite":
			card.LockedVersion = "2.0.0"
			card.Size = &types.CargoSize{ContentBytes: 0, ArchiveBytes: 100}
		default:
			card.SizeStatus = "unavailable"
			continue
		}
		card.SizeStatus = "verified"
	}
	html, err := render.Cargo(types.CargoInventory{
		Ecosystem: "cargo", Package: types.CargoPackage{Name: "fixture-crate", Version: "1.0.0"},
		Declarations: cards, WeightsRequested: weights,
	})
	if err != nil {
		return err
	}
	_, err = os.Stdout.Write(html)
	return err
}

func intPtr(value int) *int { return &value }

func floatPtr(value float64) *float64 { return &value }
