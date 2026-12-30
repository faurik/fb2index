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
	"bytes"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
)

// checkSearch posts a search query to a running server and asserts that
// exactly wantBooks books are found. It guards the trigram flow: stale IDs
// left in the in-memory index after deletions make Search fail (the book row
// is gone, HTTP 500), and a broken rebuild can crash the server with an
// "out of order" panic, so regressions surface as a non-200 response or a
// wrong count.
func checkSearch(t *testing.T, baseURL, query string, wantBooks int) {
	t.Helper()
	resp, err := http.Post(baseURL+"/search", "application/x-www-form-urlencoded",
		strings.NewReader("query="+url.QueryEscape(query)))
	if err != nil {
		t.Fatalf("search %q: %v", query, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("search %q: want HTTP OK, got %v", query, resp.StatusCode)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if n := bytes.Count(data, []byte(`class="book-card"`)); n != wantBooks {
		t.Fatalf("search %q: want %d book results, got %d:\n%s", query, wantBooks, n, data)
	}
}

// TestIncrementalReindex runs the built binary against a file-based SQLite
// database three times:
//  1. empty state -> everything is indexed;
//  2. state matches the files on disk -> everything is skipped;
//  3. one file's mtime changed -> only that file is re-indexed, its old rows
//     are removed first (book count must stay the same, not grow).
func TestIncrementalReindex(t *testing.T) {
	if err := exec.Command("go", "build").Run(); err != nil {
		t.Fatal(err)
	}

	dbPath := filepath.Join(t.TempDir(), "index.db")
	dataDir, err := filepath.Abs("testdata")
	if err != nil {
		t.Fatal(err)
	}

	// runOnce starts the server, waits until it answers, runs an optional
	// check while the server is still up, captures its log output and kills
	// it.
	runOnce := func(check func()) string {
		t.Helper()
		var log bytes.Buffer
		cmd := exec.Command("./fb2index", "-db", dbPath, "-r",
			"-http", "127.0.0.1:8092", dataDir)
		cmd.Stderr = &log
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}()

		var resp *http.Response
		for i := 0; i < 40; i++ {
			resp, err = http.Get("http://127.0.0.1:8092/")
			if err == nil {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if err != nil {
			t.Fatalf("server did not start: %v\n%s", err, log.String())
		}
		resp.Body.Close()
		if check != nil {
			check()
		}
		return log.String()
	}

	bookCount := func() int {
		t.Helper()
		ldb, err := sqlx.Connect("sqlite", dbPath)
		if err != nil {
			t.Fatal(err)
		}
		defer ldb.Close()
		var n int
		if err := ldb.Get(&n, "SELECT COUNT(*) FROM books"); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// Run 1: empty state table, everything is new.
	out := runOnce(nil)
	if !strings.Contains(out, "2 new") {
		t.Fatalf("want 2 new files in run 1, got:\n%s", out)
	}
	if n := bookCount(); n != 2 {
		t.Fatalf("want 2 books after run 1, got %d", n)
	}

	// The indexer records each archive's signature in indexed_files, in
	// the same transaction as the book rows, so run 2 can skip them.
	ldb, err := sqlx.Connect("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	var stateRows []indexedFile
	if err := ldb.Select(&stateRows, "SELECT path, size, mtime, indexed_at FROM indexed_files ORDER BY path"); err != nil {
		t.Fatal(err)
	}
	if len(stateRows) != 2 {
		t.Fatalf("want 2 state rows written by the indexer, got %d", len(stateRows))
	}
	stats := make(map[string]fileStat)
	for _, f := range collectFileStats([]string{dataDir}, true) {
		stats[f.Path] = f
	}
	for _, r := range stateRows {
		f, ok := stats[r.Path]
		if !ok {
			t.Fatalf("unexpected state row %q", r.Path)
		}
		if r.Size != f.Size || r.Mtime != f.Mtime {
			t.Fatalf("state row %q: want size %d mtime %d, got size %d mtime %d",
				r.Path, f.Size, f.Mtime, r.Size, r.Mtime)
		}
		if r.IndexedAt == 0 {
			t.Fatalf("state row %q: indexed_at not set", r.Path)
		}
	}
	if err := ldb.Close(); err != nil {
		t.Fatal(err)
	}

	// Run 2: nothing changed -> everything must be skipped.
	out = runOnce(nil)
	if !strings.Contains(out, "0 new, 0 changed, 2 unchanged") {
		t.Fatalf("want 2 unchanged files in run 2, got:\n%s", out)
	}
	if strings.Contains(out, "already indexed") {
		t.Fatalf("unchanged files must not be re-parsed, got:\n%s", out)
	}
	if n := bookCount(); n != 2 {
		t.Fatalf("want 2 books after run 2, got %d", n)
	}

	// Run 3: touch one file -> only it is re-indexed.
	target := filepath.Join(dataDir, "unzipped", "example.fb2")
	newTime := time.Now().Add(time.Hour)
	if err := os.Chtimes(target, newTime, newTime); err != nil {
		t.Fatal(err)
	}
	out = runOnce(func() {
		// The re-indexed book gets a new ID; the rebuilt trigram index must
		// not contain the old ID (Search would fail on it) and must find
		// both books exactly once.
		checkSearch(t, "http://127.0.0.1:8092", "войны", 2)
	})
	if !strings.Contains(out, "1 changed, 1 unchanged") {
		t.Fatalf("want 1 changed and 1 unchanged in run 3, got:\n%s", out)
	}
	if !strings.Contains(out, "Indexed "+target) {
		t.Fatalf("want the changed file to be re-indexed, got:\n%s", out)
	}
	// The old rows must have been deleted before re-inserting, so the book
	// count stays at 2 instead of growing.
	if n := bookCount(); n != 2 {
		t.Fatalf("want 2 books after run 3 (old rows deleted), got %d", n)
	}

	// Restore the original mtime so the testdata is left as it was.
	_ = os.Chtimes(target, time.Now(), time.Now())
}

// TestStateLossRecovery checks that if the indexed_files table is lost but
// the books remain, the next run re-parses the files, hits "already indexed"
// for their books, and the state table heals itself: the worker records the
// signature in that case too.
func TestStateLossRecovery(t *testing.T) {
	if err := exec.Command("go", "build").Run(); err != nil {
		t.Fatal(err)
	}

	dbPath := filepath.Join(t.TempDir(), "index.db")
	dataDir, err := filepath.Abs("testdata")
	if err != nil {
		t.Fatal(err)
	}

	runOnce := func() string {
		t.Helper()
		var log bytes.Buffer
		cmd := exec.Command("./fb2index", "-db", dbPath, "-r",
			"-http", "127.0.0.1:8094", dataDir)
		cmd.Stderr = &log
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}()

		var resp *http.Response
		for i := 0; i < 40; i++ {
			resp, err = http.Get("http://127.0.0.1:8094/")
			if err == nil {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if err != nil {
			t.Fatalf("server did not start: %v\n%s", err, log.String())
		}
		resp.Body.Close()
		return log.String()
	}

	count := func(q string) int {
		t.Helper()
		ldb, err := sqlx.Connect("sqlite", dbPath)
		if err != nil {
			t.Fatal(err)
		}
		defer ldb.Close()
		var n int
		if err := ldb.Get(&n, q); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// Run 1: index both files.
	out := runOnce()
	if !strings.Contains(out, "2 new") {
		t.Fatalf("want 2 new files in run 1, got:\n%s", out)
	}

	// Simulate state loss: wipe indexed_files.
	ldb, err := sqlx.Connect("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ldb.Exec("DELETE FROM indexed_files"); err != nil {
		t.Fatal(err)
	}
	if err := ldb.Close(); err != nil {
		t.Fatal(err)
	}

	// Run 2: with no state the files look new again, but their books are
	// already in the database, so the inserts report "already indexed" and
	// the worker writes the state rows again.
	out = runOnce()
	if !strings.Contains(out, "2 new") {
		t.Fatalf("want 2 new files after state loss, got:\n%s", out)
	}
	if n := strings.Count(out, "already indexed"); n != 2 {
		t.Fatalf("want 2 'already indexed' messages, got %d:\n%s", n, out)
	}
	if n := count("SELECT COUNT(*) FROM books"); n != 2 {
		t.Fatalf("want 2 books, got %d", n)
	}
	if n := count("SELECT COUNT(*) FROM indexed_files"); n != 2 {
		t.Fatalf("want 2 state rows restored by the indexer, got %d", n)
	}

	// Run 3: state is intact again -> everything is skipped.
	out = runOnce()
	if !strings.Contains(out, "0 new, 0 changed, 2 unchanged") {
		t.Fatalf("want everything unchanged after recovery, got:\n%s", out)
	}
}

// TestRemovedFiles checks that files which disappear from disk are removed
// from the DB and the state table, while state entries that simply weren't
// scanned this run (but still exist on disk) are kept.
func TestRemovedFiles(t *testing.T) {
	if err := exec.Command("go", "build").Run(); err != nil {
		t.Fatal(err)
	}

	dbPath := filepath.Join(t.TempDir(), "index.db")
	dataDir := t.TempDir()

	// Two indexable files, one in a subdirectory.
	src, err := os.ReadFile(filepath.Join("testdata", "unzipped", "example.fb2"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "one.fb2"), src, 0o644); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(dataDir, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "two.fb2"), src, 0o644); err != nil {
		t.Fatal(err)
	}
	onePath := filepath.Join(dataDir, "one.fb2")
	twoPath := filepath.Join(sub, "two.fb2")

	// runOnce starts the server over the given paths (the data directory by
	// default), waits until it answers, runs an optional check while the
	// server is still up, captures its log and kills it.
	runOnce := func(check func(), paths ...string) string {
		t.Helper()
		if len(paths) == 0 {
			paths = []string{dataDir}
		}
		var log bytes.Buffer
		cmdArgs := []string{"-db", dbPath, "-r", "-http", "127.0.0.1:8093"}
		cmdArgs = append(cmdArgs, paths...)
		cmd := exec.Command("./fb2index", cmdArgs...)
		cmd.Stderr = &log
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}()

		var resp *http.Response
		for i := 0; i < 40; i++ {
			resp, err = http.Get("http://127.0.0.1:8093/")
			if err == nil {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if err != nil {
			t.Fatalf("server did not start: %v\n%s", err, log.String())
		}
		resp.Body.Close()
		if check != nil {
			check()
		}
		return log.String()
	}

	count := func(q string, args ...any) int {
		t.Helper()
		ldb, err := sqlx.Connect("sqlite", dbPath)
		if err != nil {
			t.Fatal(err)
		}
		defer ldb.Close()
		var n int
		if err := ldb.Get(&n, q, args...); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// Run 1: index both files. The indexer records their signatures in
	// indexed_files itself, no manual seeding needed.
	out := runOnce(nil)
	if !strings.Contains(out, "2 new") {
		t.Fatalf("want 2 new files in run 1, got:\n%s", out)
	}
	if n := count("SELECT COUNT(*) FROM books"); n != 2 {
		t.Fatalf("want 2 books after run 1, got %d", n)
	}
	if n := count("SELECT COUNT(*) FROM indexed_files"); n != 2 {
		t.Fatalf("want 2 state rows written by the indexer after run 1, got %d", n)
	}

	// Run 2: scan only onePath. The second file exists on disk but is not
	// collected; it must be reported as removed but kept.
	out = runOnce(nil, onePath)
	if !strings.Contains(out, "1 removed") {
		t.Fatalf("want the unscanned file reported as removed in run 2, got:\n%s", out)
	}
	if strings.Contains(out, "removed (no longer exists)") {
		t.Fatalf("an existing file must not be deleted, got:\n%s", out)
	}
	if n := count("SELECT COUNT(*) FROM books"); n != 2 {
		t.Fatalf("want 2 books after run 2, got %d", n)
	}
	if n := count("SELECT COUNT(*) FROM indexed_files WHERE path = ?", twoPath); n != 1 {
		t.Fatalf("want the unscanned file's state row kept, got %d", n)
	}

	// Run 3: delete one file from disk and rescan the directory. Its rows
	// and state row must be removed.
	if err := os.Remove(onePath); err != nil {
		t.Fatal(err)
	}
	out = runOnce(func() {
		// The deleted book must be gone from the rebuilt trigram index:
		// only the remaining book may be found.
		checkSearch(t, "http://127.0.0.1:8093", "войны", 1)
	})
	if !strings.Contains(out, onePath+": removed (no longer exists)") {
		t.Fatalf("want the deleted file to be removed, got:\n%s", out)
	}
	if n := count("SELECT COUNT(*) FROM books"); n != 1 {
		t.Fatalf("want 1 book after removal, got %d", n)
	}
	if n := count("SELECT COUNT(*) FROM indexed_files WHERE path = ?", onePath); n != 0 {
		t.Fatalf("want the deleted file's state row gone, got %d", n)
	}
}

// TestTrigramIndexFile checks the trigram index file flow together with
// incremental re-indexing: the stored index is saved after new books are
// added, rebuilt from the database after deletions, reloaded on later runs,
// and search keeps returning correct results throughout.
func TestTrigramIndexFile(t *testing.T) {
	if err := exec.Command("go", "build").Run(); err != nil {
		t.Fatal(err)
	}

	dbPath := filepath.Join(t.TempDir(), "index.db")
	idxPath := filepath.Join(t.TempDir(), "trigrams.idx")
	dataDir := t.TempDir()

	// Two indexable files, one in a subdirectory.
	src, err := os.ReadFile(filepath.Join("testdata", "unzipped", "example.fb2"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "one.fb2"), src, 0o644); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(dataDir, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "two.fb2"), src, 0o644); err != nil {
		t.Fatal(err)
	}
	onePath := filepath.Join(dataDir, "one.fb2")
	twoPath := filepath.Join(sub, "two.fb2")

	runOnce := func(check func()) string {
		t.Helper()
		var log bytes.Buffer
		cmd := exec.Command("./fb2index", "-db", dbPath, "-idxfile", idxPath,
			"-r", "-http", "127.0.0.1:8095", dataDir)
		cmd.Stderr = &log
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}()

		var resp *http.Response
		for i := 0; i < 40; i++ {
			resp, err = http.Get("http://127.0.0.1:8095/")
			if err == nil {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if err != nil {
			t.Fatalf("server did not start: %v\n%s", err, log.String())
		}
		resp.Body.Close()
		if check != nil {
			check()
		}
		return log.String()
	}

	// Run 1: index both files and save the trigram index file.
	out := runOnce(func() {
		checkSearch(t, "http://127.0.0.1:8095", "войны", 2)
	})
	if !strings.Contains(out, "2 new") {
		t.Fatalf("want 2 new files in run 1, got:\n%s", out)
	}
	if _, err := os.Stat(idxPath); err != nil {
		t.Fatalf("want the trigram index file saved, got: %v", err)
	}

	// Run 2: delete one file. Its rows must disappear from the DB and from
	// the saved trigram index, so search only finds the remaining book.
	if err := os.Remove(onePath); err != nil {
		t.Fatal(err)
	}
	out = runOnce(func() {
		checkSearch(t, "http://127.0.0.1:8095", "войны", 1)
	})
	if !strings.Contains(out, onePath+": removed (no longer exists)") {
		t.Fatalf("want the deleted file removed in run 2, got:\n%s", out)
	}

	// Run 3: touch the remaining file. It is re-indexed under a new book
	// ID; search must still find exactly one book (no stale or duplicate
	// trigrams) and the updated index must be saved again.
	newTime := time.Now().Add(time.Hour)
	if err := os.Chtimes(twoPath, newTime, newTime); err != nil {
		t.Fatal(err)
	}
	out = runOnce(func() {
		checkSearch(t, "http://127.0.0.1:8095", "войны", 1)
	})
	if !strings.Contains(out, "1 changed") {
		t.Fatalf("want 1 changed file in run 3, got:\n%s", out)
	}

	// Run 4: nothing changed -> the saved index is loaded and search keeps
	// working.
	out = runOnce(func() {
		checkSearch(t, "http://127.0.0.1:8095", "войны", 1)
	})
	if !strings.Contains(out, "0 new, 0 changed, 1 unchanged") {
		t.Fatalf("want everything unchanged in run 4, got:\n%s", out)
	}
}

// TestReindexFlag checks that -reindex re-indexes every collected file from
// scratch: old rows are deleted first (fresh book IDs, the count doesn't
// grow), nothing hits "already indexed", and the state table is refreshed.
func TestReindexFlag(t *testing.T) {
	if err := exec.Command("go", "build").Run(); err != nil {
		t.Fatal(err)
	}

	dbPath := filepath.Join(t.TempDir(), "index.db")
	dataDir := t.TempDir()

	// Copy both testdata files so they form a flat set of two archives.
	for _, src := range []string{
		filepath.Join("testdata", "unzipped", "example.fb2"),
		filepath.Join("testdata", "zipped", "example.fb2.zip"),
	} {
		data, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dataDir, filepath.Base(src)), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	runOnce := func(extraFlags ...string) string {
		t.Helper()
		var log bytes.Buffer
		cmdArgs := []string{"-db", dbPath, "-r", "-http", "127.0.0.1:8096"}
		cmdArgs = append(cmdArgs, extraFlags...)
		cmdArgs = append(cmdArgs, dataDir)
		cmd := exec.Command("./fb2index", cmdArgs...)
		cmd.Stderr = &log
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}()

		var resp *http.Response
		var err error
		for i := 0; i < 40; i++ {
			resp, err = http.Get("http://127.0.0.1:8096/")
			if err == nil {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if err != nil {
			t.Fatalf("server did not start: %v\n%s", err, log.String())
		}
		resp.Body.Close()
		return log.String()
	}

	bookIDs := func() []int64 {
		t.Helper()
		ldb, err := sqlx.Connect("sqlite", dbPath)
		if err != nil {
			t.Fatal(err)
		}
		defer ldb.Close()
		var ids []int64
		if err := ldb.Select(&ids, "SELECT id FROM books ORDER BY id"); err != nil {
			t.Fatal(err)
		}
		return ids
	}

	stateCount := func() int {
		t.Helper()
		ldb, err := sqlx.Connect("sqlite", dbPath)
		if err != nil {
			t.Fatal(err)
		}
		defer ldb.Close()
		var n int
		if err := ldb.Get(&n, "SELECT COUNT(*) FROM indexed_files"); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// Run 1: normal first index.
	out := runOnce()
	if !strings.Contains(out, "2 new") {
		t.Fatalf("want 2 new files in run 1, got:\n%s", out)
	}
	ids1 := bookIDs()
	if len(ids1) != 2 {
		t.Fatalf("want 2 books after run 1, got %d", len(ids1))
	}

	// Run 2: nothing changed on disk, but -reindex forces a full
	// wipe-and-refill of every collected file.
	out = runOnce("-reindex")
	if !strings.Contains(out, "reindex requested") {
		t.Fatalf("want a reindex notice in run 2, got:\n%s", out)
	}
	if !strings.Contains(out, "0 new, 2 changed, 0 unchanged") {
		t.Fatalf("want all files re-indexed in run 2, got:\n%s", out)
	}
	if strings.Contains(out, "already indexed") {
		t.Fatalf("old rows must be deleted before re-inserting, got:\n%s", out)
	}
	ids2 := bookIDs()
	if len(ids2) != 2 {
		t.Fatalf("want 2 books after run 2 (old rows deleted), got %d", len(ids2))
	}
	for _, id := range ids2 {
		if id <= ids1[len(ids1)-1] {
			t.Fatalf("want fresh book IDs after reindex, got %v (were %v)", ids2, ids1)
		}
	}
	if n := stateCount(); n != 2 {
		t.Fatalf("want 2 state rows refreshed by the indexer, got %d", n)
	}
}
