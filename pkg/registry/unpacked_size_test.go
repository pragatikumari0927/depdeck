package registry

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pragatikumari0927/depdeck/pkg/cache"
	"github.com/pragatikumari0927/depdeck/pkg/types"
)

func assertUnpackedSize(t *testing.T, d *types.Dependency, want string) {
	t.Helper()
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	if got := string(fields["unpacked_size_bytes"]); got != want {
		t.Errorf("unpacked_size_bytes = %q, want %q in %s", got, want, raw)
	}
}

func TestUnpackedSizeValidation(t *testing.T) {
	for _, tc := range []struct{ name, dist, want string }{
		{"zero", `{"unpackedSize":0}`, "0"},
		{"max", `{"unpackedSize":9007199254740991}`, "9007199254740991"},
		{"absent", `{}`, ""},
		{"null", `{"unpackedSize":null}`, ""},
		{"negative", `{"unpackedSize":-1}`, ""},
		{"fraction", `{"unpackedSize":12.5}`, ""},
		{"string", `{"unpackedSize":"123"}`, ""},
		{"boolean", `{"unpackedSize":true}`, ""},
		{"object", `{"unpackedSize":{}}`, ""},
		{"array", `{"unpackedSize":[]}`, ""},
		{"unsafe integer", `{"unpackedSize":9007199254740992}`, ""},
		{"overflow", `{"unpackedSize":18446744073709551616}`, ""},
		{"bad dist", `"broken"`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := `{"name":"pkg","versions":{"1.0.0":{"license":"MIT","dist":` + tc.dist + `}},"time":{"1.0.0":"2026-01-01T00:00:00Z"}}`
			body, err := slimMetadata(strings.NewReader(raw), maxMetadataRead, maxMetadataBody)
			if err != nil {
				t.Fatal(err)
			}
			d, err := parsePackument("pkg", "*", "*", body)
			if err != nil || d.License != "MIT" || d.LastPublish != "2026-01-01T00:00:00Z" {
				t.Fatalf("other facts lost: %+v, %v", d, err)
			}
			assertUnpackedSize(t, d, tc.want)
		})
	}
}

func TestUnpackedSizeFollowsSelectedVersion(t *testing.T) {
	const metadata = `{"name":"pkg","dist-tags":{"latest":"2.0.0"},"versions":{
 "1.0.0":{"license":"MIT","dist":{"unpackedSize":0}},
 "2.0.0":{"license":"ISC","dist":{"unpackedSize":245760,"tarball":"https://invalid.example/never.tgz"}},
 "3.0.0":{"license":"BSD","dist":{"unpackedSize":53}}}}`
	var hits atomic.Int32
	srv := httptest.NewServer(muxOK(t, []byte(metadata), []byte(`{"downloads":1000}`), "", &hits))
	defer srv.Close()
	store := testStore(t)
	client := testClient(t, srv, store)
	for _, tc := range []struct{ version, license, size string }{
		{"*", "ISC", "245760"}, {"^1.0.0", "MIT", "0"}, {"3.0.0", "BSD", "53"},
	} {
		d, err := client.Fetch(context.Background(), "pkg", tc.version)
		if err != nil || d.License != tc.license || d.WeeklyDownloads == nil || *d.WeeklyDownloads != 1000 {
			t.Fatalf("%s: %+v, %v", tc.version, d, err)
		}
		assertUnpackedSize(t, d, tc.size)
		if got := hits.Load(); got != 2 {
			t.Fatalf("got %d requests, want one metadata and one downloads request", got)
		}
	}
	entry, hit, err := store.Load(sourceNPM, "pkg", cache.ClassOK)
	if err != nil || !hit || bytes.Contains(entry.Body, []byte("tarball")) {
		t.Fatalf("unexpected cache contents: %s, %v", entry.Body, err)
	}
}

func TestUnpackedSizeLegacyCache(t *testing.T) {
	const legacy = `{"name":"pkg","versions":{"1.0.0":{"license":"MIT"}}}`
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/pkg" || r.Header.Get("If-None-Match") != `"old"` {
			t.Errorf("unexpected request: %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusNotModified)
	}))
	defer srv.Close()
	store := testStore(t)
	now := time.Now()
	client := testClient(t, srv, store)
	client.now = func() time.Time { return now }
	for _, age := range []time.Duration{0, 25 * time.Hour} {
		if err := store.Put(sourceNPM, "pkg", cache.ClassOK, cache.Entry{Status: 200, ETag: `"old"`, FetchedAt: now.Add(-age), Body: []byte(legacy)}); err != nil {
			t.Fatal(err)
		}
		if err := store.Put(sourceNPMDL, "pkg", cache.ClassOK, cache.Entry{Status: 200, FetchedAt: now, Body: []byte(`{"downloads":0}`)}); err != nil {
			t.Fatal(err)
		}
		d, err := client.Fetch(context.Background(), "pkg", "*")
		if err != nil || d.License != "MIT" || d.WeeklyDownloads == nil || *d.WeeklyDownloads != 0 {
			t.Fatalf("legacy cache: %+v, %v", d, err)
		}
		assertUnpackedSize(t, d, "")
		if age == 0 && hits.Load() != 0 {
			t.Fatal("unexpected legacy cache refresh")
		}
	}
	if hits.Load() != 1 {
		t.Fatalf("expected one conditional refresh, got %d", hits.Load())
	}
}

func TestUnpackedSizeDoesNotDisplaceRequiredMetadata(t *testing.T) {
	const old = `{"name":"pkg","dist-tags":{"latest":"1.0.0"},"versions":{"1.0.0":{"license":"MIT"}},"time":null}`
	raw := strings.Replace(old, `"license":"MIT"`, `"license":"MIT","dist":{"unpackedSize":42}`, 1)
	body, err := slimMetadata(strings.NewReader(raw), maxMetadataRead, int64(len(old)))
	if err != nil || string(body) != old {
		t.Fatalf("optional size displaced metadata: %s, %v", body, err)
	}
}

// A field that differs only by case is an unrelated JSON property. It must
// neither supply a missing fact nor override zero on a fresh or cached read.
func TestExactMetricKeys(t *testing.T) {
	for _, tc := range []struct {
		name, dist, counts, size string
		missingDownloads         bool
	}{
		{"zero", `"unpackedSize":0,"UnpackedSize":99999`, `"downloads":0,"Downloads":12345`, "0", false},
		{"escaped keys", `"UNPACKEDSIZE":1,"unpacked\u0053ize":0`, `"Downloads":1,"down\u006coads":0`, "0", false},
		{"missing size", `"UNPACKEDSIZE":0`, `"downloads":0`, "", false},
		{"null size", `"unpackedSize":null,"unpackedsize":7`, `"downloads":0`, "", false},
		{"missing downloads", `"unpackedSize":0`, `"Downloads":0`, "", true},
		{"null downloads", `"unpackedSize":1`, `"downloads":null,"DOWNLOADS":42`, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			metadata := `{"name":"pkg","versions":{"1.0.0":{"license":"MIT","dist":{` + tc.dist + `}}}}`
			var hits atomic.Int32
			srv := httptest.NewServer(muxOK(t, []byte(metadata), []byte("{"+tc.counts+"}"), "", &hits))
			defer srv.Close()
			c := testClient(t, srv, testStore(t))
			for attempt := range 2 {
				dep, err := c.Fetch(t.Context(), "pkg", "1.0.0")
				if err != nil {
					t.Fatal(err)
				}
				assertUnpackedSize(t, dep, tc.size)
				if tc.missingDownloads {
					if dep.WeeklyDownloads != nil || dep.License != "" || len(dep.Errors) != 1 || dep.Errors[0].Kind != types.FetchParse {
						t.Errorf("attempt %d: expected degraded Card, got %+v", attempt, dep)
					}
				} else if dep.WeeklyDownloads == nil || *dep.WeeklyDownloads != 0 || dep.License != "MIT" || len(dep.Errors) != 0 {
					t.Errorf("attempt %d: expected zero downloads and MIT, got %+v", attempt, dep)
				}
			}
			want := int32(2)
			if tc.missingDownloads {
				want++
			} // Reuse metadata but do not cache an invalid count.
			if hits.Load() != want {
				t.Errorf("%d requests, want %d", hits.Load(), want)
			}
		})
	}
}
