package registry

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/pragatikumari0927/depdeck/internal/github"
	"github.com/pragatikumari0927/depdeck/internal/jsonfields"
	"github.com/pragatikumari0927/depdeck/pkg/cache"
)

// An absent field permits fallback. A present but unusable field must
// survive slimming as null so it still blocks package-level fallback.
type repository string

const unsupported repository = "-"

func (r *repository) UnmarshalJSON(raw []byte) error {
	var value string
	if len(raw) > 0 && raw[0] == '{' {
		if jsonfields.Object(bytes.NewReader(raw), map[string]any{"url": &value}) != nil {
			value = ""
		}
	} else if json.Unmarshal(raw, &value) != nil {
		value = ""
	}
	*r = repository(github.Declaration(value))
	if *r == "" {
		*r = unsupported
	}
	return nil
}

func (r repository) MarshalJSON() ([]byte, error) {
	if r == unsupported {
		return []byte("null"), nil
	}
	// Keep the cache representation readable by the same decoder.
	id := string(r)
	if strings.HasSuffix(id, ".git") {
		id += ".git"
	}
	return json.Marshal("github:" + id)
}

// Ignore an unrelated extension of the same name in a full npm document.
// Only slimMetadata sets the trusted marker on a new projection.
type checked bool

func (c *checked) UnmarshalJSON(raw []byte) error { *c = string(raw) == "true"; return nil }

// Projected values contain only validated ASCII, so we can bound their
// encoded cost without marshaling a second full packument on every fetch.
func (r repository) cost() int {
	switch r {
	case "":
		return 0
	case unsupported:
		return len(`,"repository":null`)
	}
	n := len(`,"repository":"github:"`) + len(r)
	if strings.HasSuffix(string(r), ".git") {
		n += 4
	}
	return n
}

func (p *packument) projectionTooLarge() bool {
	n := len(`,"repositories_checked":true`) + p.Repository.cost()
	for _, v := range p.Versions {
		if v != nil {
			n += v.Repository.cost()
		}
		if n > 256<<10 {
			return true
		}
	}
	return false
}

func (p *packument) clearRepositories() {
	p.Repository = ""
	for _, v := range p.Versions {
		if v != nil {
			v.Repository = ""
		}
	}
}

// WithRepositories scopes the legacy ETag rule to one request. Copies
// keep the session's HTTP transport and npm concurrency bound shared.
func (c *Client) WithRepositories(store *cache.Store) *Client {
	scoped := *c
	scoped.repositories = true
	if store != nil {
		scoped.store = store
	}
	return &scoped
}
