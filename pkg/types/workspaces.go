package types

// WorkspaceDeckData is the opt-in CLI workspace result.
type WorkspaceDeckData struct {
	Workspaces []WorkspaceSection `json:"workspaces"`
}

// WorkspaceSection contains Cards from one manifest in the selected project.
type WorkspaceSection struct {
	Path            string           `json:"path"`
	Name            string           `json:"name,omitempty"`
	Dependencies    []Dependency     `json:"dependencies"`
	LocalReferences []LocalReference `json:"local_references"`
}

// LocalReference records a direct declaration whose name matches a member.
type LocalReference struct {
	Name          string `json:"name"`
	Version       string `json:"version"`
	Tag           Tag    `json:"tag"`
	WorkspacePath string `json:"workspace_path"`
}
