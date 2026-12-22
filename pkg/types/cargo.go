package types

// CargoInventory describes declarations across all targets, independent of host.
type CargoInventory struct {
	Ecosystem        string             `json:"ecosystem"`
	Package          CargoPackage       `json:"package"`
	LockStatus       string             `json:"lock_status"`
	WeightsRequested bool               `json:"weights_requested"`
	Declarations     []CargoDeclaration `json:"declarations"`
}

// CargoPackage identifies the selected package without resolving inherited values.
type CargoPackage struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
}

// CargoDeclaration keeps the local name distinct from a renamed package.
type CargoDeclaration struct {
	Name          string     `json:"name"`
	Package       string     `json:"package"`
	Role          string     `json:"role"`
	Target        string     `json:"target,omitempty"`
	Requirement   string     `json:"requirement,omitempty"`
	Optional      *bool      `json:"optional,omitempty"`
	SourceKind    string     `json:"source_kind"`
	PinStatus     string     `json:"pin_status"`
	LockedVersion string     `json:"locked_version,omitempty"`
	Size          *CargoSize `json:"size,omitempty"`
	SizeStatus    string     `json:"size_status"`
}

// CargoSize contains both measurements only for a verified public archive.
type CargoSize struct {
	ArchiveBytes int64 `json:"archive_bytes"`
	ContentBytes int64 `json:"content_bytes"`
}
