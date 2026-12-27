package parser

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAmbiguousManifest(t *testing.T) {
	for _, group := range []string{"dependencies", "devDependencies", "optionalDependencies"} {
		for _, body := range []string{
			`{"%[1]s":{"a":"1"},"%[1]s":null}`,
			`{"%[1]s":{"a":"1","\u0061":"2"}}`,
			`{"%[1]s":null,"%[1]s":{"b":"2"}}`,
		} {
			path := writePkg(t, t.TempDir(), fmt.Sprintf(body, group))
			if _, err := ParseFile(path); err == nil || !strings.Contains(err.Error(), "duplicate") {
				t.Errorf("expected duplicate error for %s: %v", group, err)
			}
		}
	}
	path := writePkg(t, t.TempDir(), `{"dependencies":{"a":"1"},"devDependencies":{"a":"2"},"Dependencies":null,"extra":1,"extra":2}`)
	if d, err := ParseFile(path); err != nil || len(d) != 1 || d[0].Version != "1" {
		t.Fatalf("valid overlap: %+v %v", d, err)
	}
}

func TestAmbiguousWorkspace(t *testing.T) {
	root := t.TempDir()
	writeWorkspaceManifest(t, root, ".", `{"workspaces":["member"]}`)
	writeWorkspaceManifest(t, root, "member", `{"name":"a","dependencies":{"a":"1"},"dependencie\u0073":null}`)
	if _, e := ParseWorkspace(t.Context(), root); e == nil {
		t.Fatal("accepted ambiguous member")
	}
}

func TestReliablePins(t *testing.T) {
	dir := t.TempDir()
	path := writePkg(t, dir, `{"dependencies":{"a":"*","b":"2"}}`)
	for _, v := range []int{1, 2, 3} {
		table, prefix := "packages", "node_modules/"
		if v == 1 {
			table, prefix = "dependencies", ""
		}
		linkWant := ""
		if v == 1 {
			linkWant = "1"
		}
		for _, tc := range []struct{ fields, want string }{
			{`"version":" \t\u2003"`, ""},
			{`"version":" 1 "`, " 1 "},
			{`"version":42,"version":"1"`, ""},
			{`"version":"1","ver\u0073ion":"2"`, ""},
			{`"version":"1","Version":"2"`, "1"},
			{`"version":"1","link":true`, linkWant},
			{`"version":"1","link":"true"`, linkWant},
			{`"version":"1","link":null`, linkWant},
			{`"version":"1","link":true,"link":false`, linkWant},
			{`"version":"1","link":false`, "1"},
			{`"version":"1","Link":true`, "1"},
			{`"version":"1"},"%s\u0061":{"version":"9"`, ""},
		} {
			body := fmt.Sprintf(`{"lockfileVersion":%d,"%s":{"%sa":{%s},"%sb":{"version":"2"}}}`, v, table, prefix, strings.ReplaceAll(tc.fields, "%s", prefix), prefix)
			if err := os.WriteFile(filepath.Join(dir, "package-lock.json"), []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
			got, err := ParseFile(path)
			if err != nil || len(got) != 2 || got[0].Version != "*" || got[0].ResolvedVersion != tc.want || got[1].ResolvedVersion != "2" {
				t.Errorf("v%d %s want %q and 2, got %+v %v", v, tc.fields, tc.want, got, err)
			}
		}
	}
	for _, body := range []string{
		`{"lockfileVersion":2,"lockfileVersion":3,"packages":{"node_modules/a":{"version":"9"}}}`,
		`{"lockfileVersion":3,"packages":{},"packages":{"node_modules/a":{"version":"9"}}}`,
		`{"lockfileVersion":3,"packages":{"node_modules/a":{"version":"9"}}}{}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, "package-lock.json"), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := ParseFile(path)
		if err != nil || len(got) != 2 || got[0].ResolvedVersion != "" {
			t.Errorf("untrusted header: %+v %v", got, err)
		}
	}
}
