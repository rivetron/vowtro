package web

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const root = "../../.."

func text(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, path))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestTheLicenceOnThePageIsTheOneInTheRepository(t *testing.T) {
	if text(t, "LICENSE") != text(t, "app/ui/public/licences/agpl-3.0.txt") {
		t.Error("LICENSE and app/ui/public/licences/agpl-3.0.txt differ")
	}
}

// A file under the commercial licence has to say so in its name and its first line, and must not be part of the
// community edition.
func TestTheEditionsStayApart(t *testing.T) {
	const says = "// Part of the commercial edition of Vowtro, not under the AGPL: see LICENSING.md.\n\n//go:build ee\n"
	found := 0
	err := fs.WalkDir(os.DirFS(filepath.Join(root, "app")), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "node_modules" || d.Name() == "dist" {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		commercial := strings.Contains(path, ".ee.") || strings.Contains(path, ".ee_test.")
		if commercial {
			found++
		}
		if body := text(t, "app/"+path); commercial != strings.HasPrefix(body, says) || commercial != strings.Contains(body, "\n//go:build ee\n") {
			t.Errorf("%s: its name, first line and build tag do not agree on the edition", path)
		}
		return nil
	})
	if err != nil || found == 0 {
		t.Fatal(found, err)
	}
}
