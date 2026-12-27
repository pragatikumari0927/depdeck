package parser

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// Include disk reads, manifest parsing and pin extraction in each sample.
func BenchmarkDirectPins(b *testing.B) {
	for _, sizes := range [][2]int{{100, 10}, {5000, 1}, {10000, 100}, {50000, 500}} {
		n, k := sizes[0], sizes[1]
		b.Run(fmt.Sprintf("entries=%d/direct=%d", n, k), func(b *testing.B) {
			dir := b.TempDir()
			deps := map[string]string{}
			packages := make(map[string]any, n)
			entry := map[string]string{"version": "1.2.3", "license": "MIT", "resolved": "https://example.invalid/a.tgz"}
			for i := 0; i < n; i++ {
				name := fmt.Sprintf("p%d", i)
				packages["node_modules/"+name] = entry
				if i < k {
					deps[name] = "*"
				}
			}
			for file, obj := range map[string]any{"package.json": map[string]any{"dependencies": deps}, "package-lock.json": map[string]any{"lockfileVersion": 3, "packages": packages}} {
				buf, err := json.Marshal(obj)
				if err != nil {
					b.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, file), buf, 0600); err != nil {
					b.Fatal(err)
				}
			}
			path := filepath.Join(dir, "package.json")
			b.ReportAllocs()
			for b.Loop() {
				got, err := ParseFile(path)
				if err != nil || len(got) != k {
					b.Fatalf("dependencies=%d err=%v", len(got), err)
				}
				for _, dep := range got {
					if dep.ResolvedVersion != "1.2.3" {
						b.Fatal("lost direct pin")
					}
				}
			}
		})
	}
}
