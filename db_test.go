// This program is free software: you can redistribute it and/or modify it
// under the terms of the GNU General Public License as published by the
// Software Foundation, either version 3 of the License, or (at your option)
// any later version.
//
// This program is distributed in the hope that it will be useful, but
// WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the GNU General
// Public License for more details.
//
// You should have received a copy of the GNU General Public License along
// with this program.  If not, see <http://www.gnu.org/licenses/>.

package main

import (
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/jmoiron/sqlx"
)

// TestBindPlaceholders covers the "?" -> "$n" rewrite used for PostgreSQL:
// correct numbering, question marks inside string literals left alone, and
// no-op behaviour for the sqlite and mysql engines.
func TestBindPlaceholders(t *testing.T) {
	saved := engine
	defer func() { engine = saved }()

	tests := []struct {
		name   string
		engine int
		in     string
		want   string
	}{
		{
			name:   "postgres single placeholder",
			engine: enginePostgres,
			in:     "SELECT id FROM genres WHERE name = ?",
			want:   "SELECT id FROM genres WHERE name = $1",
		},
		{
			name:   "postgres multiple placeholders numbered in order",
			engine: enginePostgres,
			in:     "SELECT id FROM authors WHERE last_name = ? AND first_name = ? AND middle_name = ? AND nickname = ?",
			want:   "SELECT id FROM authors WHERE last_name = $1 AND first_name = $2 AND middle_name = $3 AND nickname = $4",
		},
		{
			name:   "postgres IN list",
			engine: enginePostgres,
			in:     "DELETE FROM book_genres WHERE book_id IN (?,?,?)",
			want:   "DELETE FROM book_genres WHERE book_id IN ($1,$2,$3)",
		},
		{
			name:   "postgres LIMIT OFFSET",
			engine: enginePostgres,
			in:     "SELECT id FROM books ORDER BY title LIMIT ? OFFSET ?",
			want:   "SELECT id FROM books ORDER BY title LIMIT $1 OFFSET $2",
		},
		{
			name:   "postgres ON CONFLICT upsert",
			engine: enginePostgres,
			in:     "INSERT INTO indexed_files (path, size, mtime, indexed_at) VALUES (?, ?, ?, ?) ON CONFLICT (path) DO UPDATE SET size = EXCLUDED.size",
			want:   "INSERT INTO indexed_files (path, size, mtime, indexed_at) VALUES ($1, $2, $3, $4) ON CONFLICT (path) DO UPDATE SET size = EXCLUDED.size",
		},
		{
			name:   "postgres keeps ? inside string literals",
			engine: enginePostgres,
			in:     "SELECT id FROM t WHERE name = '?' AND x = ?",
			want:   "SELECT id FROM t WHERE name = '?' AND x = $1",
		},
		{
			name:   "postgres doubled quotes toggle literal state",
			engine: enginePostgres,
			in:     "SELECT '?' AS q, '' AS e, ? AS p",
			want:   "SELECT '?' AS q, '' AS e, $1 AS p",
		},
		{
			name:   "postgres query without placeholders is unchanged",
			engine: enginePostgres,
			in:     "SELECT lastval()",
			want:   "SELECT lastval()",
		},
		{
			name:   "postgres ddl is unchanged",
			engine: enginePostgres,
			in:     "CREATE TABLE IF NOT EXISTS indexed_files (path TEXT PRIMARY KEY, size BIGINT, mtime BIGINT, indexed_at BIGINT)",
			want:   "CREATE TABLE IF NOT EXISTS indexed_files (path TEXT PRIMARY KEY, size BIGINT, mtime BIGINT, indexed_at BIGINT)",
		},
		{
			name:   "sqlite keeps ? placeholders",
			engine: engineSqlite,
			in:     "INSERT OR IGNORE INTO book_genres (book_id, genre_id) VALUES (?, ?)",
			want:   "INSERT OR IGNORE INTO book_genres (book_id, genre_id) VALUES (?, ?)",
		},
		{
			name:   "mysql keeps ? placeholders",
			engine: engineMysql,
			in:     "INSERT INTO indexed_files (path, size, mtime, indexed_at) VALUES (?, ?, ?, ?) ON DUPLICATE KEY UPDATE size = VALUES(size)",
			want:   "INSERT INTO indexed_files (path, size, mtime, indexed_at) VALUES (?, ?, ?, ?) ON DUPLICATE KEY UPDATE size = VALUES(size)",
		},
		{
			name:   "mysql keeps question mark in literal",
			engine: engineMysql,
			in:     "SELECT id FROM t WHERE name = '?' AND x = ?",
			want:   "SELECT id FROM t WHERE name = '?' AND x = ?",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			engine = tt.engine
			if got := bindPlaceholders(tt.in); got != tt.want {
				t.Errorf("bindPlaceholders(%q) =\n  %q\nwant\n  %q", tt.in, got, tt.want)
			}
		})
	}
}

// TestTruncateName covers the name-length cap applied before storing genres,
// authors and sequences: PostgreSQL's btree index row limit (~2704 bytes)
// makes oversized unique-indexed values fail on insert (SQLSTATE 54000).
func TestTruncateName(t *testing.T) {
	repeat := func(s string, n int) string {
		var b strings.Builder
		for i := 0; i < n; i++ {
			b.WriteString(s)
		}
		return b.String()
	}

	exact := repeat("a", 255)
	longASCII := repeat("x", 5000)
	longCyr := repeat("я", 5000) // 2 bytes per rune
	mb200 := repeat("あ", 200)    // 3 bytes per rune, 600 bytes total

	tests := []struct {
		name    string
		in      string
		want    string
		wantOK  bool // result must be valid UTF-8
		checkFn func(t *testing.T, got string)
	}{
		{
			name:   "short name unchanged",
			in:     "Мерлен",
			want:   "Мерлен",
			wantOK: true,
		},
		{
			name:   "exactly 255 runes unchanged",
			in:     exact,
			want:   exact,
			wantOK: true,
		},
		{
			name: "long ASCII name truncated to 255 runes",
			in:   longASCII,
			checkFn: func(t *testing.T, got string) {
				if n := len([]rune(got)); n != 255 {
					t.Errorf("got %d runes, want 255", n)
				}
				if got != repeat("x", 255) {
					t.Errorf("truncated name mismatch")
				}
			},
			wantOK: true,
		},
		{
			name: "long Cyrillic name truncated to 255 runes and stays valid UTF-8",
			in:   longCyr,
			checkFn: func(t *testing.T, got string) {
				if n := len([]rune(got)); n != 255 {
					t.Errorf("got %d runes, want 255", n)
				}
			},
			wantOK: true,
		},
		{
			name:   "200-rune multibyte name (600 bytes) unchanged",
			in:     mb200,
			want:   mb200,
			wantOK: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := truncateName(tt.in)
			if tt.checkFn != nil {
				tt.checkFn(t, got)
			}
			if tt.want != "" && got != tt.want {
				t.Errorf("truncateName result mismatch (len got=%d want=%d)", len(got), len(tt.want))
			}
			if tt.wantOK && !utf8.ValidString(got) {
				t.Errorf("result is not valid UTF-8")
			}
		})
	}
}

// TestGetOrInsertSequenceTruncation verifies the fix end-to-end through the
// sequence insertion path: an overlong series name is stored truncated, and
// another name sharing the same 255-rune prefix maps to the same sequence.
func TestGetOrInsertSequenceTruncation(t *testing.T) {
	saved := engine
	defer func() { engine = saved }()

	ldb, err := sqlx.Connect("sqlite", filepath.Join(t.TempDir(), "seq.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer ldb.Close()
	engine = engineSqlite
	db = ldb

	ldb.MustExec("CREATE TABLE sequences (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT UNIQUE)")

	d := Indexer{}
	d.sequenceStmt, err = ldb.Preparex("SELECT id FROM sequences WHERE name = ?")
	if err != nil {
		t.Fatal(err)
	}
	defer d.sequenceStmt.Close()
	d.insertSequenceStmt, err = ldb.Preparex("INSERT INTO sequences (name) VALUES (?)")
	if err != nil {
		t.Fatal(err)
	}
	defer d.insertSequenceStmt.Close()
	d.lastInsertIDStmt, err = ldb.Preparex("SELECT last_insert_rowid()")
	if err != nil {
		t.Fatal(err)
	}
	defer d.lastInsertIDStmt.Close()

	// Normal short name: inserted once, found again on second call.
	id1, ins1, err := d.getOrInsertSequence("Мерлен")
	if err != nil || !ins1 {
		t.Fatalf("short name insert: id=%d inserted=%v err=%v", id1, ins1, err)
	}
	id1b, ins1b, err := d.getOrInsertSequence("Мерлен")
	if err != nil || ins1b || id1b != id1 {
		t.Fatalf("short name lookup: id=%d inserted=%v err=%v", id1b, ins1b, err)
	}

	// Overlong name: stored truncated to 255 runes.
	var b strings.Builder
	for i := 0; i < 5000; i++ {
		b.WriteString("я")
	}
	long := b.String()
	id2, ins2, err := d.getOrInsertSequence(long)
	if err != nil || !ins2 {
		t.Fatalf("long name insert: id=%d inserted=%v err=%v", id2, ins2, err)
	}
	var stored string
	err = ldb.Get(&stored, "SELECT name FROM sequences WHERE id = ?", id2)
	if err != nil {
		t.Fatal(err)
	}
	if n := len([]rune(stored)); n != 255 {
		t.Fatalf("stored name has %d runes, want 255", n)
	}
	if !utf8.ValidString(stored) {
		t.Fatalf("stored name is not valid UTF-8")
	}

	// A different overlong name sharing the same 255-rune prefix maps to
	// the same sequence instead of creating a second row or failing.
	b.Reset()
	b.WriteString(stored)
	for i := 0; i < 300; i++ {
		b.WriteString("х")
	}
	long2 := b.String()
	id3, ins3, err := d.getOrInsertSequence(long2)
	if err != nil {
		t.Fatalf("long2 name: err=%v", err)
	}
	if ins3 || id3 != id2 {
		t.Fatalf("long2 name: id=%d inserted=%v, want id=%d inserted=false", id3, ins3, id2)
	}

	var count int
	ldb.Get(&count, "SELECT COUNT(*) FROM sequences")
	if count != 2 {
		t.Fatalf("sequences count = %d, want 2", count)
	}
}

// TestTrimDBValue covers the whitespace trim applied to values before they
// are inserted: spaces, tabs, carriage returns and NBSP are removed from
// the start and end of every line, interior content stays intact.
func TestTrimDBValue(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "clean value unchanged", in: "Мерлен", want: "Мерлен"},
		{name: "surrounding spaces", in: "  Мерлен  ", want: "Мерлен"},
		{name: "surrounding tabs and CR", in: "\t\rМерлен\r\n\t", want: "Мерлен\n"},
		{name: "NBSP around value", in: "\u00a0Мерлен\u00a0", want: "Мерлен"},
		{name: "per-line trim keeps interior", in: "  line one  \n\tline\u00a0two\n line three  \n", want: "line one\nline\u00a0two\nline three\n"},
		{name: "only whitespace trims to empty lines", in: " \t\r\n\u00a0", want: "\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := trimDBValue(tt.in); got != tt.want {
				t.Errorf("trimDBValue(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

// TestGetOrInsertGenreTrim verifies the trim end-to-end through the genre
// insertion path: a padded and a clean genre name map to the same row and
// the stored value is stored clean.
func TestGetOrInsertGenreTrim(t *testing.T) {
	saved := engine
	defer func() { engine = saved }()

	ldb, err := sqlx.Connect("sqlite", filepath.Join(t.TempDir(), "genre.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer ldb.Close()
	engine = engineSqlite
	db = ldb

	ldb.MustExec("CREATE TABLE genres (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT UNIQUE)")

	d := Indexer{}
	d.genreStmt, err = ldb.Preparex("SELECT id FROM genres WHERE name = ?")
	if err != nil {
		t.Fatal(err)
	}
	defer d.genreStmt.Close()
	d.insertGenreStmt, err = ldb.Preparex("INSERT INTO genres (name) VALUES (?)")
	if err != nil {
		t.Fatal(err)
	}
	defer d.insertGenreStmt.Close()
	d.lastInsertIDStmt, err = ldb.Preparex("SELECT last_insert_rowid()")
	if err != nil {
		t.Fatal(err)
	}
	defer d.lastInsertIDStmt.Close()

	// Clean name first.
	id1, ins1, err := d.getOrInsertGenre("sf_fantasy")
	if err != nil || !ins1 {
		t.Fatalf("clean name insert: id=%d inserted=%v err=%v", id1, ins1, err)
	}

	// Same name padded with spaces, tabs, CR and NBSP: must find the same
	// row instead of inserting a second one.
	id2, ins2, err := d.getOrInsertGenre(" \t sf_fantasy\r\u00a0")
	if err != nil {
		t.Fatalf("padded name: err=%v", err)
	}
	if ins2 || id2 != id1 {
		t.Fatalf("padded name: id=%d inserted=%v, want id=%d inserted=false", id2, ins2, id1)
	}

	// Stored value is the clean one.
	var stored string
	err = ldb.Get(&stored, "SELECT name FROM genres WHERE id = ?", id1)
	if err != nil {
		t.Fatal(err)
	}
	if stored != "sf_fantasy" {
		t.Fatalf("stored name = %q, want %q", stored, "sf_fantasy")
	}

	var count int
	ldb.Get(&count, "SELECT COUNT(*) FROM genres")
	if count != 1 {
		t.Fatalf("genres count = %d, want 1", count)
	}
}

// TestGetOrInsertAuthorTrim verifies the trim through the author insertion
// path: a padded and a clean author map to the same row.
func TestGetOrInsertAuthorTrim(t *testing.T) {
	saved := engine
	defer func() { engine = saved }()

	ldb, err := sqlx.Connect("sqlite", filepath.Join(t.TempDir(), "author.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer ldb.Close()
	engine = engineSqlite
	db = ldb

	ldb.MustExec(`CREATE TABLE authors (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		first_name TEXT, middle_name TEXT, last_name TEXT, nickname TEXT,
		UNIQUE (first_name, middle_name, last_name, nickname))`)

	d := Indexer{}
	d.authorStmt, err = ldb.Preparex("SELECT id FROM authors WHERE last_name = ? AND first_name = ? AND middle_name = ? AND nickname = ?")
	if err != nil {
		t.Fatal(err)
	}
	defer d.authorStmt.Close()
	d.insertAuthorStmt, err = ldb.Preparex("INSERT INTO authors (first_name, middle_name, last_name, nickname) VALUES (?, ?, ?, ?)")
	if err != nil {
		t.Fatal(err)
	}
	defer d.insertAuthorStmt.Close()
	d.lastInsertIDStmt, err = ldb.Preparex("SELECT last_insert_rowid()")
	if err != nil {
		t.Fatal(err)
	}
	defer d.lastInsertIDStmt.Close()

	clean := author{FirstName: "Иван", LastName: "Пятерочкин"}
	id1, ins1, err := d.getOrInsertAuthor(clean)
	if err != nil || !ins1 {
		t.Fatalf("clean author insert: id=%d inserted=%v err=%v", id1, ins1, err)
	}

	padded := author{FirstName: "  Иван\u00a0", LastName: "\tПятерочкин\r"}
	id2, ins2, err := d.getOrInsertAuthor(padded)
	if err != nil {
		t.Fatalf("padded author: err=%v", err)
	}
	if ins2 || id2 != id1 {
		t.Fatalf("padded author: id=%d inserted=%v, want id=%d inserted=false", id2, ins2, id1)
	}

	var count int
	ldb.Get(&count, "SELECT COUNT(*) FROM authors")
	if count != 1 {
		t.Fatalf("authors count = %d, want 1", count)
	}
}
