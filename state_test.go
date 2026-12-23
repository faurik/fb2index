// This program is free software: you can redistribute it and/or modify it
// under the terms of the GNU General Public License as published by the
// Free Software Foundation, either version 3 of the License, or (at your
// option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU General Public License for more details.
//
// You should have received a copy of the GNU General Public License
// along with this program.  If not, see <https://www.gnu.org/licenses/>.

package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jmoiron/sqlx"
)

func TestCollectFileStats(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, "a.fb2"), "a")
	writeTestFile(t, filepath.Join(sub, "b.fb2"), "b")
	writeTestFile(t, filepath.Join(sub, "c.zip"), "c")
	writeTestFile(t, filepath.Join(dir, "ignore.txt"), "x")

	// Non-recursive: a bare directory is not indexable (same as before).
	files := collectFileStats([]string{dir}, false)
	if len(files) != 0 {
		t.Fatalf("want nothing for a directory without -r, got %v", files)
	}

	// Non-recursive: an explicit file argument is collected.
	files = collectFileStats([]string{filepath.Join(dir, "a.fb2")}, false)
	if len(files) != 1 || filepath.Base(files[0].Path) != "a.fb2" {
		t.Fatalf("want only a.fb2, got %v", files)
	}

	// Recursive: all three indexable files, nothing else.
	files = collectFileStats([]string{dir}, true)
	if len(files) != 3 {
		t.Fatalf("want 3 files with -r, got %d: %v", len(files), files)
	}
	byName := map[string]fileStat{}
	for _, f := range files {
		byName[filepath.Base(f.Path)] = f
	}
	if s, ok := byName["a.fb2"]; !ok || s.Size == 0 || s.Mtime == 0 {
		t.Fatalf("want non-zero size and mtime for a.fb2, got %+v", s)
	}
	if _, ok := byName["ignore.txt"]; ok {
		t.Fatal("non-indexable file must be skipped")
	}
}

func TestClassifyFiles(t *testing.T) {
	files := []fileStat{
		{Path: "new.fb2", Size: 10, Mtime: 100},
		{Path: "same.fb2", Size: 20, Mtime: 200},
		{Path: "mod.fb2", Size: 30, Mtime: 300},
	}
	state := map[string]indexedFile{
		"same.fb2":  {Path: "same.fb2", Size: 20, Mtime: 200},
		"mod.fb2":   {Path: "mod.fb2", Size: 31, Mtime: 300}, // size differs
		"gone.fb2":  {Path: "gone.fb2", Size: 40, Mtime: 400},
	}

	ch := classifyFiles(files, state)

	if len(ch.New) != 1 || ch.New[0].Path != "new.fb2" {
		t.Fatalf("want new.fb2 in New, got %v", ch.New)
	}
	if len(ch.Unchanged) != 1 || ch.Unchanged[0].Path != "same.fb2" {
		t.Fatalf("want same.fb2 in Unchanged, got %v", ch.Unchanged)
	}
	if len(ch.Changed) != 1 || ch.Changed[0].Path != "mod.fb2" {
		t.Fatalf("want mod.fb2 in Changed, got %v", ch.Changed)
	}
	if len(ch.Removed) != 1 || ch.Removed[0] != "gone.fb2" {
		t.Fatalf("want gone.fb2 in Removed, got %v", ch.Removed)
	}
}

func TestLoadIndexedFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.db")
	ldb, err := sqlx.Connect("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer ldb.Close()
	engine = engineSqlite
	db = ldb
	initIndexedFiles()

	_, err = db.Exec("INSERT INTO indexed_files (path, size, mtime, indexed_at) VALUES (?, ?, ?, ?)",
		"book.fb2", int64(111), int64(222), int64(333))
	if err != nil {
		t.Fatal(err)
	}

	state, err := loadIndexedFiles()
	if err != nil {
		t.Fatal(err)
	}
	f, ok := state["book.fb2"]
	if !ok {
		t.Fatal("want book.fb2 in state")
	}
	if f.Size != 111 || f.Mtime != 222 || f.IndexedAt != 333 {
		t.Fatalf("want state row 111/222/333, got %+v", f)
	}
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}