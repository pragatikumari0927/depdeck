package registry

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pragatikumari0927/depdeck/pkg/cache"
)

func TestRepositorySelection(t *testing.T) {
	for _, tc := range []struct{ field, want string }{
		{"", "org/root"},
		{`,"repository":null`, ""},
		{`,"repository":false`, ""},
		{`,"repository":"git@github.com:org/project.git"`, ""},
		{`,"repository":{"url":"https://github.com/org/private?token=never"}`, ""},
		{`,"repository":{"directory":"never","url":"git+https://github.com/ORG/Chosen.git/"}`, "org/chosen"},
	} {
		raw := `{"name":"pkg","repository":"github:org/root","dist-tags":{"latest":"2.0.0"},"versions":{"1.0.0":{"license":"MIT"` + tc.field + `},"2.0.0":{"repository":"github:org/latest"}}}`
		slim, err := slimMetadata(strings.NewReader(raw), maxMetadataRead, maxMetadataBody)
		if err != nil || bytes.Contains(slim, []byte("never")) {
			t.Fatal(err, string(slim))
		}
		for constraint, want := range map[string]string{"^1": tc.want, "*": "org/latest"} {
			dep, err := parsePackument("pkg", constraint, constraint, slim)
			if err != nil || dep.Repository != want {
				t.Fatalf("%s %s: %+v (%v)", slim, constraint, dep, err)
			}
		}
	}
}

func TestLegacyRepositoryRefresh(t *testing.T) {
	store := testStore(t)
	now := time.Now()
	const old = `{"name":"pkg","repository":"github:ignored/legacy","versions":{"1.0.0":{"license":"MIT"}}}`
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("If-None-Match") != "" || r.URL.Path != "/pkg" {
			t.Errorf("unexpected conditional refresh or downloads call")
		}
		_, _ = fmt.Fprint(w, `{"name":"pkg","repository":"github:org/repo","versions":{"1.0.0":{"license":"MIT"}}}`)
	}))
	defer srv.Close()
	if err := store.Put(sourceNPMDL, "pkg", cache.ClassOK, cache.Entry{Status: 200, FetchedAt: now, Body: []byte(`{"downloads":0}`)}); err != nil {
		t.Fatal(err)
	}
	c := testClient(t, srv, store).WithRepositories(store)
	for _, age := range []time.Duration{0, 25 * time.Hour} {
		if err := store.Put(sourceNPM, "pkg", cache.ClassOK, cache.Entry{ETag: `"stale"`, FetchedAt: now.Add(-age), Status: 200, Body: []byte(old)}); err != nil {
			t.Fatal(err)
		}
		dep, err := c.Fetch(context.Background(), "pkg", "*")
		if err != nil || dep.License != "MIT" || dep.WeeklyDownloads == nil {
			t.Fatalf("%+v %v", dep, err)
		}
		if age == 0 && (dep.Repository != "" || calls.Load() != 0) {
			t.Fatal("legacy entry not reused")
		}
		if age != 0 && (dep.Repository != "org/repo" || calls.Load() != 1) {
			t.Fatal("expired entry did not obtain full metadata")
		}
	}
}

func TestRepositoryProjectionBounds(t *testing.T) {
	const old = `{"name":"pkg","dist-tags":{"latest":"1.0.0"},"versions":{"1.0.0":{"license":"MIT","dist":{"unpackedSize":7}}},"time":null}`
	raw := strings.Replace(old, `"name":"pkg"`, `"name":"pkg","repository":"github:org/repo"`, 1)
	slim, err := slimMetadata(strings.NewReader(raw), maxMetadataRead, int64(len(old)))
	if err != nil || string(slim) != old {
		t.Fatalf("displaced npm data %s: %v", slim, err)
	}
	var rawLarge strings.Builder
	rawLarge.WriteString(`{"name":"pkg","versions":{"1.0.0":{"license":"MIT"}`)
	for i := 1; i <= 3000; i++ {
		fmt.Fprintf(&rawLarge, `,"1.0.%d":{"repository":"github:org/%s"}`, i, strings.Repeat("a", 95))
	}
	rawLarge.WriteString("}}")
	slim, err = slimMetadata(strings.NewReader(rawLarge.String()), maxMetadataRead, maxMetadataBody)
	var p packument
	if err != nil || json.Unmarshal(slim, &p) != nil || !bool(p.RepositoriesChecked) || bytes.Contains(slim, []byte("github:")) || len(p.Versions) != 3001 {
		t.Fatal("excess projection retained or marker lost")
	}
}

func TestExactRepositoryKeys(t *testing.T) {
	for _, tc := range []struct{ root, version, want string }{
		{`"Repository":"github:x/fake"`, "", ""},
		{`"repository":"github:x/root"`, `,"Repository":"github:x/fake"`, "x/root"},
		{`"repository":"github:x/root"`, `,"repository":null,"Repository":"github:x/fake"`, ""},
		{`"repository":"github:x/root"`, `,"repository":{"url":null,"URL":"github:x/fake"}`, ""},
		{`"repository":"github:x/root"`, `,"repository":{"u\u0072l":"github:x/real","URL":"github:x/fake"}`, "x/real"},
	} {
		raw := `{"name":"p",` + tc.root + `,"versions":{"1.0.0":{"license":"MIT"` + tc.version + `}},"repositories_checked":true}`
		slim, err := slimMetadata(strings.NewReader(raw), maxMetadataRead, maxMetadataBody)
		if err != nil {
			t.Fatal(err)
		}
		for _, body := range [][]byte{[]byte(raw), slim} {
			dep, err := parsePackument("p", "*", "*", body)
			if err != nil || dep.Repository != tc.want || dep.License != "MIT" {
				t.Errorf("%s: want %q and MIT, got %+v, %v", body, tc.want, dep, err)
			}
		}
	}
	const old = `{"name":"p","repository":"github:x/fake","versions":{"1.0.0":{}},"REPOSITORIES_CHECKED":true}`
	if dep, err := parsePackument("p", "*", "*", []byte(old)); err != nil || dep.Repository != "" {
		t.Errorf("trusted noncanonical cache marker: %+v %v", dep, err)
	}
}

func TestRepositoryLatestKey(t *testing.T) {
	raw := `{"name":"pkg","dist-tags":{"latest":"1.0.0","LATEST":"2.0.0"},"versions":{"1.0.0":{"license":"MIT","repository":"github:x/right"},"2.0.0":{"repository":"github:x/wrong"}}}`
	slim, err := slimMetadata(strings.NewReader(raw), maxMetadataRead, maxMetadataBody)
	if err != nil {
		t.Fatal(err)
	}
	dep, err := parsePackument("pkg", "*", "*", slim)
	if err != nil || dep.Repository != "x/right" || dep.License != "MIT" {
		t.Fatalf("case variant changed selection: %+v %v", dep, err)
	}
}
