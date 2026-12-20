package pipeline

import (
	"context"
	"fmt"
	"sort"

	"github.com/pragatikumari0927/depdeck/pkg/parser"
	"github.com/pragatikumari0927/depdeck/pkg/registry"
	"github.com/pragatikumari0927/depdeck/pkg/types"
)

// AssessWorkspace assesses the public dependencies in validated scan input.
func AssessWorkspace(ctx context.Context, project parser.WorkspaceProject, opt Options) (types.WorkspaceDeckData, error) {
	if err := ctx.Err(); err != nil {
		return types.WorkspaceDeckData{}, err
	}
	memberPaths := make(map[string]string)
	cards := 0
	for _, roster := range project.Rosters {
		cards += len(roster.Dependencies)
		if roster.Name == "" {
			continue
		}
		if !registry.ValidPackageName(roster.Name) {
			return types.WorkspaceDeckData{}, fmt.Errorf("invalid npm name %q in workspace section %q", roster.Name, roster.Path)
		}
		if roster.Path != "." {
			memberPaths[roster.Name] = roster.Path
		}
	}
	opt, err := opt.ready()
	if err != nil {
		return types.WorkspaceDeckData{}, err
	}

	data := types.WorkspaceDeckData{Workspaces: make([]types.WorkspaceSection, 0, len(project.Rosters))}
	// Section slices point into one fixed-capacity set of assessment slots.
	public := make([]types.Dependency, 0, cards)
	for _, roster := range project.Rosters {
		section := types.WorkspaceSection{Path: roster.Path, Name: roster.Name, LocalReferences: []types.LocalReference{}}
		start := len(public)
		for _, dep := range roster.Dependencies {
			if member, local := memberPaths[dep.Name]; local {
				section.LocalReferences = append(section.LocalReferences, types.LocalReference{
					Name: dep.Name, Version: dep.Version, Tag: dep.Tag, WorkspacePath: member,
				})
				continue
			}
			public = append(public, dep)
		}
		section.Dependencies = public[start:len(public):len(public)]
		sortDependencies(section.Dependencies)
		// The parser already chose one Tag per name.
		sort.Slice(section.LocalReferences, func(i, j int) bool {
			return section.LocalReferences[i].Name < section.LocalReferences[j].Name
		})
		data.Workspaces = append(data.Workspaces, section)
	}
	if err := assessAll(ctx, public, opt); err != nil {
		return types.WorkspaceDeckData{}, err
	}
	if err := opt.enrich(ctx, public); err != nil {
		return types.WorkspaceDeckData{}, err
	}
	return data, nil
}
