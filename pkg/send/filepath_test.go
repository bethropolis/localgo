package send

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGetFilesWithRelativePaths_Exclude(t *testing.T) {
	root := t.TempDir()
	mustWrite := func(rel string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("keep.txt")
	mustWrite("skip.tmp")
	mustWrite("sub/a.txt")
	mustWrite("node_modules/pkg/index.js")

	got, err := getFilesWithRelativePaths([]string{root}, []string{"*.tmp", "node_modules"})
	if err != nil {
		t.Fatal(err)
	}

	var want []string
	for p := range got {
		rel, _ := filepath.Rel(root, p)
		want = append(want, filepath.ToSlash(rel))
	}
	wantSet := map[string]bool{}
	for _, w := range want {
		wantSet[w] = true
	}

	if !wantSet["keep.txt"] || !wantSet["sub/a.txt"] {
		t.Errorf("expected keep.txt and sub/a.txt, got %v", want)
	}
	if wantSet["skip.tmp"] {
		t.Error("skip.tmp should be excluded")
	}
	if wantSet["node_modules/pkg/index.js"] {
		t.Error("node_modules should be pruned")
	}
}
