package registry

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pragatikumari0927/depdeck/pkg/cache"
)

func TestLegacyLicenses(t *testing.T) {
	for _, tc := range []struct{ name, version string }{
		{"async", "0.9.0"},
		{"passport", "0.2.0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := fixture(t, tc.name+"-legacy.json")
			slim, err := slimMetadata(bytes.NewReader(raw), maxMetadataRead, maxMetadataBody)
			if err != nil || bytes.Contains(slim, []byte("url")) || bytes.Contains(slim, []byte("http")) {
				t.Fatalf("unexpected retained metadata %s, %v", slim, err)
			}
			for _, body := range [][]byte{raw, slim} {
				d, err := parsePackument(tc.name, tc.version, tc.version, body)
				if err != nil || d.License != "MIT" || d.LastPublish == "" {
					t.Fatalf("license for %s@%s: %+v, %v", tc.name, tc.version, d, err)
				}
			}
		})
	}
}

func TestSelectedVersionLicense(t *testing.T) {
	for _, tc := range []struct{ fields, want string }{
		{`"licenses":[{"type":"MIT"}],"license":" ISC "`, " ISC "},
		{`"license":" \u2003","licenses":[{"type":" MIT "},{"type":"ISC"},{"type":"MIT"}]`, "MIT OR ISC"},
		{`"license":null,"licenses":[null,1,"MIT",{},{"type":false},{"type":" \u202e "},{"type":"A\u001bBC"}]`, "ABC"},
		{`"license":"","licenses":[{"ty\u0070e":"MIT"}]`, "MIT"},
		{`"Licenses":[{"type":"MIT"}],"licenses":[{"Type":"ISC"},{"url":"MIT"}]`, ""},
		{`"licenses":{"type":"MIT"}`, ""},
		{`"licenses":null`, ""},
		{`"licenses":[]`, ""},
	} {
		body := fmt.Sprintf(`{"name":"pkg","licenses":[{"type":"root"}],"versions":{"1.0.0":{%s},"2.0.0":{"licenses":[{"type":"other"}]}}}`, tc.fields)
		slim, err := slimMetadata(strings.NewReader(body), maxMetadataRead, maxMetadataBody)
		if err != nil {
			t.Fatal(err)
		}
		d, err := parsePackument("pkg", "1", "1", slim)
		if err != nil || d.License != tc.want {
			t.Errorf("fields %s: %+v, %v, want license %q", tc.fields, d, err, tc.want)
		}
	}
}

func TestLegacyLicenseCacheRefresh(t *testing.T) {
	now := time.Now()
	store := testStore(t)
	const old = `{"name":"async","versions":{"0.9.0":{"license":null}}}`
	if err := store.Put(sourceNPM, "async", cache.ClassOK, cache.Entry{Status: 200, ETag: `"v1"`, FetchedAt: now, Body: []byte(old)}); err != nil {
		t.Fatal(err)
	}
	var requests atomic.Int32
	raw := fixture(t, "async-legacy.json")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/downloads/") {
			_, _ = fmt.Fprint(w, `{"downloads":0}`)
			return
		}
		call := requests.Add(1)
		if r.Header.Get("If-None-Match") == `"v1"` {
			if call != 2 {
				t.Error("old cache lost license information and requires a full refresh")
			}
			w.WriteHeader(http.StatusNotModified)
			return
		}
		if call != 1 {
			t.Error("expected conditional refresh after migration")
		}
		w.Header().Set("ETag", `"v1"`)
		_, _ = w.Write(raw)
	}))
	defer srv.Close()
	c := testClient(t, srv, store)
	c.now = func() time.Time { return now }
	for _, tc := range []struct {
		advance time.Duration
		license string
		calls   int32
	}{
		{0, "", 0},
		{25 * time.Hour, "MIT", 1},
		{0, "MIT", 1},
		{25 * time.Hour, "MIT", 2},
	} {
		now = now.Add(tc.advance)
		d, err := c.Fetch(context.Background(), "async", "0.9.0")
		if err != nil || d.License != tc.license || len(d.Errors) > 0 || requests.Load() != tc.calls {
			t.Fatalf("license %q after %d requests: %+v, %v, requests %d", tc.license, tc.calls, d, err, requests.Load())
		}
	}
}

func TestMissingLicenseAfterProjection(t *testing.T) {
	// A genuinely missing license must still allow conditional refresh.
	const old = `{"repositories_checked":true,"name":"pkg","dist-tags":{"latest":""},"versions":{"1.0.0":{"license":null}},"time":null}`
	body, err := slimMetadata(strings.NewReader(old), maxMetadataRead, maxMetadataBody)
	var p packument
	if err != nil || p.decode(bytes.NewReader(body)) != nil || p.needsLicenseRefresh() {
		t.Fatalf("unnecessary full refresh: %s, %v", body, err)
	}
	body, err = slimMetadata(strings.NewReader(old), maxMetadataRead, int64(len(old)))
	if err != nil || string(body) != old {
		t.Fatalf("marker displaced metadata: %s, %v", body, err)
	}
}
