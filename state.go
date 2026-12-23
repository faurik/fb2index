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
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// fileStat is the cheap signature of an indexable file used for incremental
// re-indexing: size + mtime only, no content hashing and no zip parsing.
type fileStat struct {
	Path  string
	Size  int64
	Mtime int64 // Unix nanoseconds
}

// indexedFile is a row of the indexed_files state table: what the previous
// run saw for one archive file.
type indexedFile struct {
	Path      string `db:"path"`
	Size      int64  `db:"size"`
	Mtime     int64  `db:"mtime"`
	IndexedAt int64  `db:"indexed_at"`
}

// loadIndexedFiles reads the previous run's state into a map keyed by path.
func loadIndexedFiles() (map[string]indexedFile, error) {
	var rows []indexedFile
	if err := db.Select(&rows, "SELECT path, size, mtime, indexed_at FROM indexed_files"); err != nil {
		return nil, err
	}
	m := make(map[string]indexedFile, len(rows))
	for _, r := range rows {
		m[r.Path] = r
	}
	return m, nil
}

// removeIndexedFileState deletes the state row of a file that disappeared
// from disk. Callers must have removed the corresponding book rows first.
func removeIndexedFileState(path string) error {
	_, err := db.Exec(bindPlaceholders("DELETE FROM indexed_files WHERE path = ?"), path)
	return err
}

// collectFileStats walks the given paths and collects a cheap signature
// (size + mtime) for every indexable file, respecting recursion for
// directories. Errors are logged and skipped, like the old on-the-fly walk.
func collectFileStats(paths []string, recursive bool) []fileStat {
	var out []fileStat

	collect := func(path string, fi os.FileInfo) {
		if !isRegular(fi) {
			return
		}
		if !strings.HasSuffix(path, ".zip") && !strings.HasSuffix(path, ".fb2") {
			return
		}
		out = append(out, fileStat{
			Path:  path,
			Size:  fi.Size(),
			Mtime: fi.ModTime().UnixNano(),
		})
	}

	for _, p := range paths {
		fi, err := os.Stat(p)
		if err != nil {
			log.Printf("%s: stat: %v", p, err)
			continue
		}

		if recursive && fi.IsDir() {
			err := filepath.Walk(p, func(path string, fi os.FileInfo, err error) error {
				if err != nil {
					log.Printf("%s: %v", path, err)
					return nil
				}
				collect(path, fi)
				return nil
			})
			if err != nil {
				log.Printf("%s: %v", p, err)
			}
			continue
		}

		if !strings.HasSuffix(p, ".zip") && !strings.HasSuffix(p, ".fb2") {
			log.Printf("%s: not an indexable file", p)
			continue
		}

		collect(p, fi)
	}

	return out
}

// fileChanges is the result of comparing the collected files against the
// stored state.
type fileChanges struct {
	New       []fileStat // not in state at all
	Changed   []fileStat // in state, but size or mtime differ
	Unchanged []fileStat // identical to state
	Removed   []string   // in state, but not collected in this run
}

// classifyFiles compares collected file signatures against the stored state
// using only size + mtime, so the check costs one stat per file and no I/O
// beyond the directory walk.
func classifyFiles(files []fileStat, state map[string]indexedFile) fileChanges {
	var ch fileChanges

	seen := make(map[string]bool, len(files))
	for _, f := range files {
		seen[f.Path] = true
		prev, ok := state[f.Path]
		switch {
		case !ok:
			ch.New = append(ch.New, f)
		case prev.Size == f.Size && prev.Mtime == f.Mtime:
			ch.Unchanged = append(ch.Unchanged, f)
		default:
			ch.Changed = append(ch.Changed, f)
		}
	}

	for path := range state {
		if !seen[path] {
			ch.Removed = append(ch.Removed, path)
		}
	}
	sort.Strings(ch.Removed)

	return ch
}
