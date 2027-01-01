// This program is free software: you can redistribute it and/or modify it
// under the terms of the GNU General Public License as published by the Free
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
	"database/sql"
	_ "embed"
	"encoding/gob"
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	mysql "github.com/go-sql-driver/mysql"
	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/jmoiron/sqlx"
	"gitlab.com/opennota/fb2index/trigram"
	ini "gopkg.in/ini.v1"
	sqlite3 "modernc.org/sqlite"
	sqlite3lib "modernc.org/sqlite/lib"
)

var (
	db *sqlx.DB

	ErrNoRows         = sql.ErrNoRows
	ErrAlreadyIndexed = errors.New("already indexed")

	engine         int
	engineSqlite   = 0
	engineMysql    = 1
	enginePostgres = 2

	indexerType     int
	indexerInternal = 10
	indexerLike     = 11
	indexerFulltext = 12
)

type Indexer struct {
	jobs                   <-chan book
	done                   chan bool
	tx                     *sqlx.Tx
	genreStmt              *sqlx.Stmt
	authorStmt             *sqlx.Stmt
	sequenceStmt           *sqlx.Stmt
	lastInsertIDStmt       *sqlx.Stmt
	insertGenreStmt        *sqlx.Stmt
	insertAuthorStmt       *sqlx.Stmt
	insertSequenceStmt     *sqlx.Stmt
	insertBookStmt         *sqlx.Stmt
	insertBookToGenreStmt  *sqlx.Stmt
	insertBookToAuthorStmt *sqlx.Stmt
	insertBookToTrStmt     *sqlx.Stmt
	insertBookToSeqStmt    *sqlx.Stmt
	upsertIndexedFileStmt  *sqlx.Stmt
}

type TrigramIndexFile struct {
	AuthorIndex   trigram.Index
	SequenceIndex trigram.Index
	BookIndex     trigram.Index
}

// mustPreparex prepares a statement for the current engine. On PostgreSQL
// "?" placeholders are rewritten to "$n" first, because pgx v5 sends the
// query verbatim and PostgreSQL does not accept "?".
func mustPreparex(tx *sqlx.Tx, sql string) *sqlx.Stmt {
	stmt, err := tx.Preparex(bindPlaceholders(sql))
	if err != nil {
		panic(err)
	}
	return stmt
}

// ident quotes an SQL identifier for the current database engine.
// SQLite and MySQL accept backticks; PostgreSQL requires double quotes.
// Needed for reserved words like desc and offset.
func ident(name string) string {
	if engine == enginePostgres {
		return `"` + name + `"`
	}
	return "`" + name + "`"
}

// bindPlaceholders rewrites MySQL/SQLite-style "?" placeholders into
// PostgreSQL's "$1, $2, ..." numbering. pgx v5 does not translate "?" itself,
// so every query sent to PostgreSQL must already use "$n" placeholders.
// It is a no-op for the other engines, so sqlite and mysql queries pass
// through unchanged. Question marks inside single-quoted string literals
// are left alone (doubled quotes toggle the literal state, as SQL
// itself does).
func bindPlaceholders(sql string) string {
	if engine != enginePostgres {
		return sql
	}
	var b strings.Builder
	b.Grow(len(sql) + 8)
	n := 0
	inString := false
	for i := 0; i < len(sql); i++ {
		c := sql[i]
		switch {
		case c == '\'':
			inString = !inString
			b.WriteByte(c)
		case c == '?' && !inString:
			n++
			b.WriteByte('$')
			b.WriteString(strconv.Itoa(n))
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// maxNameLen limits the length of names stored in the genres, authors and
// sequences tables. A PostgreSQL btree index row must fit in about 2704
// bytes, so a unique index over an overly long name fails on insert
// (SQLSTATE 54000). 255 characters matches the MySQL name(255) prefix
// limit, keeping the engines consistent.
const maxNameLen = 255

// truncateName cuts s down to at most maxNameLen characters. Counting runes
// instead of bytes never splits a UTF-8 sequence; s is returned unchanged
// when it is already short enough.
func truncateName(s string) string {
	if len(s) <= maxNameLen {
		return s
	}
	r := []rune(s)
	if len(r) <= maxNameLen {
		return s
	}
	return string(r[:maxNameLen])
}

// trimDBValue removes whitespace and similar characters (spaces, tabs,
// carriage returns, non-breaking spaces) from the beginning and the end of
// every line of s, leaving the interior content intact. Applied to values
// before they are inserted, so values differing only by surrounding or
// per-line whitespace deduplicate to the same database row.
func trimDBValue(s string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = strings.Trim(line, trimDBCutset)
	}
	return strings.Join(lines, "\n")
}

// trimDBCutset is the set of characters trimDBValue removes from the ends
// of each line: ASCII spaces, tabs and carriage returns plus the Unicode
// space characters commonly found in book metadata (NBSP and friends).
const trimDBCutset = " \t\r\u00a0\u2000\u2001\u2002\u2003\u2004\u2005\u2006\u2007\u2008\u2009\u200a\u202f\u205f\u3000"

// likeOperator returns the case-insensitive substring match operator for the
// current engine. PostgreSQL's LIKE is case-sensitive, ILIKE is not, so ILIKE
// is used there to match MySQL/SQLite behavior.
func likeOperator() string {
	if engine == enginePostgres {
		return "ILIKE"
	}
	return "LIKE"
}

func NewIndexer(jobs <-chan book) *Indexer {
	tx := db.MustBegin()

	genreStmt := mustPreparex(tx, "SELECT id FROM genres WHERE name = ?")
	authorStmt := mustPreparex(tx, "SELECT id FROM authors WHERE last_name = ? AND first_name = ? AND middle_name = ? AND nickname = ?")
	sequenceStmt := mustPreparex(tx, "SELECT id FROM sequences WHERE name = ?")
	insertAuthorStmt := mustPreparex(tx, "INSERT INTO authors (first_name, middle_name, last_name, nickname) VALUES (?, ?, ?, ?)")
	insertSequenceStmt := mustPreparex(tx, "INSERT INTO sequences (name) VALUES (?)")

	var lastInsertIDStmt *sqlx.Stmt
	var insertGenreStmt *sqlx.Stmt
	var insertBookStmt *sqlx.Stmt
	var insertBookToGenreStmt *sqlx.Stmt
	var insertBookToAuthorStmt *sqlx.Stmt
	var insertBookToTrStmt *sqlx.Stmt
	var insertBookToSeqStmt *sqlx.Stmt
	var upsertIndexedFileStmt *sqlx.Stmt

	if engine == engineMysql {
		insertGenreStmt = mustPreparex(tx, "INSERT INTO genres (name, `desc`, meta) VALUES (?, '', '')")
		insertBookStmt = mustPreparex(tx, "INSERT INTO books (title, lang, archive, filename, offset, compressed_size, uncompressed_size, crc32) VALUES (?, ?, ?, ?, ?, ?, ?, ?)")
		lastInsertIDStmt = mustPreparex(tx, "SELECT LAST_INSERT_ID()")
		insertBookToGenreStmt = mustPreparex(tx, "INSERT IGNORE INTO book_genres (book_id, genre_id) VALUES (?, ?)")
		insertBookToAuthorStmt = mustPreparex(tx, "INSERT IGNORE INTO book_authors (book_id, author_id) VALUES (?, ?)")
		insertBookToTrStmt = mustPreparex(tx, "INSERT IGNORE INTO book_translators (book_id, author_id) VALUES (?, ?)")
		insertBookToSeqStmt = mustPreparex(tx, "INSERT IGNORE INTO book_sequences (book_id, sequence_id, number) VALUES (?, ?, ?)")
		upsertIndexedFileStmt = mustPreparex(tx, "INSERT INTO indexed_files (path, size, mtime, indexed_at) VALUES (?, ?, ?, ?) ON DUPLICATE KEY UPDATE size = VALUES(size), mtime = VALUES(mtime), indexed_at = VALUES(indexed_at)")
	} else if engine == enginePostgres {
		// "desc" and "offset" are reserved words in PostgreSQL and must be quoted.
		insertGenreStmt = mustPreparex(tx, `INSERT INTO genres (name, "desc", meta) VALUES (?, '', '') ON CONFLICT (name) DO NOTHING`)
		insertBookStmt = mustPreparex(tx, `INSERT INTO books (title, lang, archive, filename, "offset", compressed_size, uncompressed_size, crc32) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`)
		lastInsertIDStmt = mustPreparex(tx, "SELECT lastval()")
		insertBookToGenreStmt = mustPreparex(tx, "INSERT INTO book_genres (book_id, genre_id) VALUES (?, ?) ON CONFLICT DO NOTHING")
		insertBookToAuthorStmt = mustPreparex(tx, "INSERT INTO book_authors (book_id, author_id) VALUES (?, ?) ON CONFLICT DO NOTHING")
		insertBookToTrStmt = mustPreparex(tx, "INSERT INTO book_translators (book_id, author_id) VALUES (?, ?) ON CONFLICT DO NOTHING")
		insertBookToSeqStmt = mustPreparex(tx, "INSERT INTO book_sequences (book_id, sequence_id, number) VALUES (?, ?, ?) ON CONFLICT DO NOTHING")
		upsertIndexedFileStmt = mustPreparex(tx, `INSERT INTO indexed_files (path, size, mtime, indexed_at) VALUES (?, ?, ?, ?) ON CONFLICT (path) DO UPDATE SET size = EXCLUDED.size, mtime = EXCLUDED.mtime, indexed_at = EXCLUDED.indexed_at`)
	} else {
		insertGenreStmt = mustPreparex(tx, "INSERT INTO genres (name, `desc`, meta) VALUES (?, '', '')")
		insertBookStmt = mustPreparex(tx, "INSERT INTO books (title, lang, archive, filename, offset, compressed_size, uncompressed_size, crc32) VALUES (?, ?, ?, ?, ?, ?, ?, ?)")
		lastInsertIDStmt = mustPreparex(tx, "SELECT last_insert_rowid()")
		insertBookToGenreStmt = mustPreparex(tx, "INSERT OR IGNORE INTO book_genres (book_id, genre_id) VALUES (?, ?)")
		insertBookToAuthorStmt = mustPreparex(tx, "INSERT OR IGNORE INTO book_authors (book_id, author_id) VALUES (?, ?)")
		insertBookToTrStmt = mustPreparex(tx, "INSERT OR IGNORE INTO book_translators (book_id, author_id) VALUES (?, ?)")
		insertBookToSeqStmt = mustPreparex(tx, "INSERT OR IGNORE INTO book_sequences (book_id, sequence_id, number) VALUES (?, ?, ?)")
		upsertIndexedFileStmt = mustPreparex(tx, "INSERT INTO indexed_files (path, size, mtime, indexed_at) VALUES (?, ?, ?, ?) ON CONFLICT(path) DO UPDATE SET size = excluded.size, mtime = excluded.mtime, indexed_at = excluded.indexed_at")
	}

	d := &Indexer{
		jobs:                   jobs,
		done:                   make(chan bool),
		tx:                     tx,
		genreStmt:              genreStmt,
		authorStmt:             authorStmt,
		sequenceStmt:           sequenceStmt,
		lastInsertIDStmt:       lastInsertIDStmt,
		insertGenreStmt:        insertGenreStmt,
		insertAuthorStmt:       insertAuthorStmt,
		insertSequenceStmt:     insertSequenceStmt,
		insertBookStmt:         insertBookStmt,
		insertBookToGenreStmt:  insertBookToGenreStmt,
		insertBookToAuthorStmt: insertBookToAuthorStmt,
		insertBookToTrStmt:     insertBookToTrStmt,
		insertBookToSeqStmt:    insertBookToSeqStmt,
		upsertIndexedFileStmt:  upsertIndexedFileStmt,
	}

	go d.worker()
	return d
}

func (d *Indexer) Done() <-chan bool { return d.done }

//nolint:unparam
func (d *Indexer) Close() error {
	_ = d.genreStmt.Close()
	_ = d.authorStmt.Close()
	_ = d.sequenceStmt.Close()
	_ = d.lastInsertIDStmt.Close()
	_ = d.insertGenreStmt.Close()
	_ = d.insertAuthorStmt.Close()
	_ = d.insertSequenceStmt.Close()
	_ = d.insertBookStmt.Close()
	_ = d.insertBookToGenreStmt.Close()
	_ = d.insertBookToAuthorStmt.Close()
	_ = d.insertBookToTrStmt.Close()
	_ = d.insertBookToSeqStmt.Close()
	_ = d.upsertIndexedFileStmt.Close()

	return nil
}

func buildTrigrams() {
	// Make trigram indexes from the existing data.

	// Start from empty indexes so this is a true rebuild: re-indexing
	// deletes rows and rebuilds from the database, and adding trigrams on
	// top of old entries would duplicate IDs and leave deleted books
	// searchable.
	trgmAuthorIndex = trigram.NewIndex()
	trgmSequenceIndex = trigram.NewIndex()
	trgmBookIndex = trigram.NewIndex()

	// Authors

	type author struct {
		ID         uint32
		FirstName  string `db:"first_name"`
		MiddleName string `db:"middle_name"`
		LastName   string `db:"last_name"`
		Nickname   string
	}

	var authors []author
	err := db.Select(&authors, "SELECT * FROM authors ORDER BY id")
	if err != nil {
		panic(err)
	}
	mAuthors := make(map[uint32][]trigram.T, len(authors))
	for _, a := range authors {
		tt := trigram.Extract(a.FirstName)
		tt = append(tt, trigram.Extract(a.MiddleName)...)
		tt = append(tt, trigram.Extract(a.LastName)...)
		tt = append(tt, trigram.Extract(a.Nickname)...)
		mAuthors[a.ID] = tt
		trgmAuthorIndex.AddTrigrams(a.ID, tt)
	}

	// Sequences
	type sequence struct {
		Name string
		ID   uint32
	}
	var sequences []sequence
	err = db.Select(&sequences, "SELECT * FROM sequences ORDER BY id")
	if err != nil {
		panic(err)
	}
	mSequences := make(map[uint32][]trigram.T, len(sequences))
	for _, s := range sequences {
		tt := trigram.Extract(s.Name)
		mSequences[s.ID] = tt
		trgmSequenceIndex.AddTrigrams(s.ID, tt)
	}

	// Books
	type book struct {
		ID    uint32
		Title string
	}
	var books []book
	err = db.Select(&books, "SELECT id, title FROM books ORDER BY id")
	if err != nil {
		panic(err)
	}

	authorsStmt, err := db.Preparex(bindPlaceholders("SELECT author_id FROM book_authors WHERE book_id = ? ORDER BY author_id"))
	if err != nil {
		panic(err)
	}
	defer authorsStmt.Close()

	translatorsStmt, err := db.Preparex(bindPlaceholders("SELECT author_id FROM book_translators WHERE book_id = ? ORDER BY author_id"))
	if err != nil {
		panic(err)
	}
	defer translatorsStmt.Close()

	sequencesStmt, err := db.Preparex(bindPlaceholders("SELECT sequence_id FROM book_sequences WHERE book_id = ? ORDER BY sequence_id"))
	if err != nil {
		panic(err)
	}
	defer sequencesStmt.Close()

	for _, b := range books {
		trgmBookIndex.Add(b.ID, b.Title)

		var authorIDs []uint32
		var translatorIDs []uint32
		var sequenceIDs []uint32

		err := authorsStmt.Select(&authorIDs, b.ID)
		if err != nil {
			panic(err)
		}
		for _, id := range authorIDs {
			trgmBookIndex.AddTrigrams(b.ID, mAuthors[id])
		}

		err = translatorsStmt.Select(&translatorIDs, b.ID)
		if err != nil {
			panic(err)
		}
		for _, id := range translatorIDs {
			trgmBookIndex.AddTrigrams(b.ID, mAuthors[id])
		}

		err = sequencesStmt.Select(&sequenceIDs, b.ID)
		if err != nil {
			panic(err)
		}
		for _, id := range sequenceIDs {
			trgmBookIndex.AddTrigrams(b.ID, mSequences[id])
		}
	}
}

//go:embed sql/sqlite_schema.sql
var sqliteSchema string

func initDB() {
	if *dataSource == "postgres" {
		engine = enginePostgres
		pgIni, err := ini.Load("postgres.ini")
		if err != nil {
			panic(err)
		}
		var (
			user     = pgIni.Section("POSTGRES").Key("user").String()
			password = pgIni.Section("POSTGRES").Key("password").String()
			host     = pgIni.Section("POSTGRES").Key("host").String()
			port     = pgIni.Section("POSTGRES").Key("port").String()
			database = pgIni.Section("POSTGRES").Key("database").String()
			tls      = pgIni.Section("POSTGRES").Key("tls").MustInt(0)
			sslmode  string
		)

		if host == "" {
			host = "127.0.0.1"
		}
		if port == "" {
			port = "5432"
		}
		if database == "" {
			database = "fb2index"
		}
		switch tls {
		case 0:
			sslmode = "disable"
		case 1:
			sslmode = "verify-ca"
		case 2:
			sslmode = "require"
		default:
			sslmode = "disable"
		}

		dsn := fmt.Sprintf("host=%s port=%s user=%s password=%s dbname=%s sslmode=%s",
			host, port, user, password, database, sslmode)

		ldb, err := sqlx.Open("pgx", dsn)
		if err != nil {
			panic(err)
		}
		// See "Important settings" section.
		ldb.SetConnMaxLifetime(time.Minute * 3)
		ldb.SetMaxOpenConns(10)
		ldb.SetMaxIdleConns(10)
		db = ldb
	} else if *dataSource == "mysql" {
		engine = engineMysql
		mysqlIni, err := ini.Load("mysql.ini")
		if err != nil {
			panic(err)
		}
		var (
			user      = mysqlIni.Section("MYSQL").Key("user").String()
			password  = mysqlIni.Section("MYSQL").Key("password").String()
			host      = mysqlIni.Section("MYSQL").Key("host").String()
			port      = mysqlIni.Section("MYSQL").Key("port").String()
			database  = mysqlIni.Section("MYSQL").Key("database").String()
			tls       = mysqlIni.Section("MYSQL").Key("tls").MustInt(0)
			tlsSwitch string
		)

		if port != "" {
			host = fmt.Sprintf("%s:%s", host, port)
		}
		if database == "" {
			database = "fb2index"
		}
		switch tls {
		case 0:
			tlsSwitch = ""
		case 1:
			tlsSwitch = "tls=true"
		case 2:
			tlsSwitch = "tls=skip-verify"
		}

		ldb, err := sqlx.Open("mysql", fmt.Sprintf("%s:%s@(%s)/%s?%s", user, password, host, database, tlsSwitch))
		if err != nil {
			panic(err)
		}
		// See "Important settings" section.
		ldb.SetConnMaxLifetime(time.Minute * 3)
		ldb.SetMaxOpenConns(10)
		ldb.SetMaxIdleConns(10)
		db = ldb
	} else {
		engine = engineSqlite
		ldb := sqlx.MustConnect("sqlite", *dataSource)
		db = ldb
		db.MustExec(sqliteSchema)
	}

	initIndexedFiles()
}

// initTrigrams builds or loads the in-memory trigram indexes. If rebuild is
// true, a stored index file is ignored and the indexes are rebuilt from the
// database — needed after rows were deleted for re-indexing, because the
// stored file still contains trigrams of the deleted books.
func initTrigrams(rebuild bool) {
	if indexerType != indexerInternal {
		return
	}
	if rebuild {
		buildTrigrams()
		return
	}
	if *indexFile != "" {
		if _, err := os.Stat(*indexFile); os.IsNotExist(err) {
			buildTrigrams()
			if err := saveTrigrams(); err != nil {
				log.Printf("Error saving index: %v", err)
			}
		} else {
			if err := loadTrigrams(); err != nil {
				log.Printf("Error loading index: %v; rebuilding from scratch...", err)
				buildTrigrams()
			}
		}
	} else {
		buildTrigrams()
	}
}

// deleteIndexedArchive removes all database rows belonging to one archive
// file: its book row(s) and the links in book_genres, book_authors,
// book_translators and book_sequences. There are no cascade foreign keys,
// so the link tables must be cleaned up explicitly. Used before re-indexing
// a changed file so that metadata edits take effect.
func deleteIndexedArchive(archive string) error {
	var ids []uint32
	if err := db.Select(&ids, bindPlaceholders("SELECT id FROM books WHERE archive = ?"), archive); err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}

	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	for _, table := range []string{"book_genres", "book_authors", "book_translators", "book_sequences"} {
		if _, err := db.Exec(bindPlaceholders("DELETE FROM "+table+" WHERE book_id IN ("+placeholders+")"), args...); err != nil {
			return err
		}
	}

	_, err := db.Exec(bindPlaceholders("DELETE FROM books WHERE archive = ?"), archive)
	return err
}

// initIndexedFiles ensures the indexed_files state table exists. It is also
// executed for pre-existing databases (created before the table was added),
// so no manual schema update is needed when upgrading.
func initIndexedFiles() {
	var ddl string
	switch engine {
	case engineMysql:
		ddl = `CREATE TABLE IF NOT EXISTS indexed_files (
			id INTEGER PRIMARY KEY AUTO_INCREMENT,
			path VARCHAR(512),
			size BIGINT,
			mtime BIGINT,
			indexed_at BIGINT,
			UNIQUE (path(255))
		) CHARACTER SET UTF8MB4 COLLATE UTF8MB4_unicode_ci`
	case enginePostgres:
		ddl = `CREATE TABLE IF NOT EXISTS indexed_files (
			path TEXT PRIMARY KEY,
			size BIGINT,
			mtime BIGINT,
			indexed_at BIGINT
		)`
	default:
		ddl = `CREATE TABLE IF NOT EXISTS indexed_files (
			path TEXT PRIMARY KEY,
			size INTEGER,
			mtime INTEGER,
			indexed_at INTEGER
		)`
	}
	db.MustExec(ddl)
}

func saveTrigrams() error {
	f, err := os.Create(*indexFile)
	if err != nil {
		return fmt.Errorf("can't create file %s to save index to: %w", *indexFile, err)
	}
	defer f.Close()
	enc := gob.NewEncoder(f)
	idx := TrigramIndexFile{
		AuthorIndex:   trgmAuthorIndex,
		SequenceIndex: trgmSequenceIndex,
		BookIndex:     trgmBookIndex,
	}
	err = enc.Encode(idx)
	if err != nil {
		return fmt.Errorf("can't encode index to file %s: %w", *indexFile, err)
	}
	return nil
}

func loadTrigrams() error {
	f, err := os.Open(*indexFile)
	if err != nil {
		return fmt.Errorf("can't open file %s to load index from: %w", *indexFile, err)
	}
	defer f.Close()
	dec := gob.NewDecoder(f)
	var idx TrigramIndexFile
	err = dec.Decode(&idx)
	if err != nil {
		return fmt.Errorf("can't decode index from file %s: %w", *indexFile, err)
	}
	trgmAuthorIndex = idx.AuthorIndex
	trgmSequenceIndex = idx.SequenceIndex
	trgmBookIndex = idx.BookIndex
	return nil
}

func (d *Indexer) worker() {
	defer close(d.done)

	failed := make(map[string]bool)
	for book := range d.jobs {
		err := d.indexBook(book)
		switch {
		case err == nil:
		case err == ErrAlreadyIndexed:
			log.Printf("%s/%s: already indexed", book.Archive, book.Filename)
		default:
			log.Printf("%s/%s: failed to add book: %v", book.Archive, book.Filename, err)
			failed[book.Archive] = true
		}
		if err == nil || err == ErrAlreadyIndexed {
			// Record the archive's signature in the same transaction as
			// the book rows, so the next run can skip it. "already
			// indexed" also means the archive is present in the database.
			if uerr := d.upsertIndexedFile(book); uerr != nil {
				log.Printf("%s: failed to record indexing state: %v", book.Archive, uerr)
			}
		}
	}

	// Archives that had at least one book fail to insert are not recorded
	// as indexed, so the next run retries them.
	for archive := range failed {
		if _, err := d.tx.Exec(bindPlaceholders("DELETE FROM indexed_files WHERE path = ?"), archive); err != nil {
			log.Printf("%s: failed to clear indexing state: %v", archive, err)
		}
	}

	err := d.tx.Commit()
	if err != nil {
		log.Printf("Commit failed: %v", err)
		if err2 := d.tx.Rollback(); err2 != nil {
			log.Printf("Rollback failed: %v", err2)
		}
	}
}

func (d *Indexer) lastInsertID() (id uint32, err error) {
	err = d.lastInsertIDStmt.Get(&id)
	return
}

// upsertIndexedFile records the archive's signature (size in bytes and
// modification time as Unix nanoseconds, observed when the file was
// collected) in the indexed_files table. It runs inside the indexer
// transaction, so the state row is committed together with the book rows.
func (d *Indexer) upsertIndexedFile(b book) error {
	_, err := d.upsertIndexedFileStmt.Exec(b.Archive, b.Size, b.Mtime, time.Now().Unix())
	return err
}

func (d *Indexer) getOrInsertGenre(g string) (id uint32, inserted bool, err error) {
	// Trim surrounding whitespace before looking up or inserting, so a
	// padded and a clean genre name map to the same row.
	g = trimDBValue(g)
	err = d.genreStmt.Get(&id, g)
	if err != sql.ErrNoRows {
		return
	}

	_, err = d.insertGenreStmt.Exec(g)
	if err != nil {
		return
	}

	id, err = d.lastInsertID()
	return id, err == nil, err
}

func (d *Indexer) getOrInsertAuthor(a author) (id uint32, inserted bool, err error) {
	// Same PostgreSQL btree row size limit as for sequences: the unique
	// index spans all four name columns, so cap every component before
	// looking it up or inserting it. Truncating before the SELECT keeps
	// dedup consistent.
	// Trim surrounding whitespace before truncating and looking up, so a
	// padded and a clean name map to the same row, then cap every component
	// before the SELECT or INSERT.
	a.FirstName = trimDBValue(a.FirstName)
	a.MiddleName = trimDBValue(a.MiddleName)
	a.LastName = trimDBValue(a.LastName)
	a.Nickname = trimDBValue(a.Nickname)
	a.FirstName = truncateName(a.FirstName)
	a.MiddleName = truncateName(a.MiddleName)
	a.LastName = truncateName(a.LastName)
	a.Nickname = truncateName(a.Nickname)
	err = d.authorStmt.Get(&id, a.LastName, a.FirstName, a.MiddleName, a.Nickname)
	if err != sql.ErrNoRows {
		return
	}

	_, err = d.insertAuthorStmt.Exec(a.FirstName, a.MiddleName, a.LastName, a.Nickname)
	if err != nil {
		return
	}

	id, err = d.lastInsertID()
	return id, err == nil, err
}

func (d *Indexer) getOrInsertSequence(name string) (id uint32, inserted bool, err error) {
	// PostgreSQL's btree unique index rejects rows larger than ~2704 bytes
	// (SQLSTATE 54000), so cap the name length before looking it up or
	// inserting it. Truncating before the SELECT keeps dedup consistent:
	// two books sharing the first 255 characters map to the same sequence.
	name = trimDBValue(name)
	name = truncateName(name)
	err = d.sequenceStmt.Get(&id, name)
	if err != sql.ErrNoRows {
		return
	}

	_, err = d.insertSequenceStmt.Exec(name)
	if err != nil {
		return
	}

	id, err = d.lastInsertID()
	return id, err == nil, err
}

func (d *Indexer) indexBook(b book) error {
	// Trim surrounding whitespace from the inserted metadata so padded and
	// clean values map to the same row. Archive and filename are left as
	// they are: they are the filesystem signature used for incremental
	// state, not user-facing text.
	b.Title = trimDBValue(b.Title)
	b.Lang = trimDBValue(b.Lang)
	_, err := d.insertBookStmt.Exec(b.Title, b.Lang, b.Archive, b.Filename, b.Offset, b.CompressedSize, b.UncompressedSize, b.CRC32)
	if err != nil {
		switch engine {
		case engineMysql:
			if sqlErr, ok := err.(*mysql.MySQLError); ok && sqlErr.Number == 1062 {
				return ErrAlreadyIndexed
			}
		case enginePostgres:
			if sqlErr, ok := err.(*pgconn.PgError); ok && sqlErr.Code == pgerrcode.UniqueViolation {
				return ErrAlreadyIndexed
			}
		default:
			// SQLite reports extended result codes: a unique violation is
			// SQLITE_CONSTRAINT_UNIQUE (2067), whose primary code in the low
			// byte is SQLITE_CONSTRAINT (19). Mask down to the primary code so
			// any constraint violation from the insert (the book is already
			// indexed) is recognized as ErrAlreadyIndexed.
			var sqliteErr *sqlite3.Error
			if errors.As(err, &sqliteErr) && sqliteErr.Code()&0xff == sqlite3lib.SQLITE_CONSTRAINT {
				return ErrAlreadyIndexed
			}
		}
		return err
	}

	bookID, err := d.lastInsertID()
	if err != nil {
		return err
	}

	var trigrams []trigram.T

	for _, g := range b.Genres {
		genreID, _, err := d.getOrInsertGenre(g.Name)
		if err != nil {
			return err
		}

		_, err = d.insertBookToGenreStmt.Exec(bookID, genreID)
		if err != nil {
			return err
		}
	}

	for _, a := range b.Authors {
		authorID, inserted, err := d.getOrInsertAuthor(a)
		if err != nil {
			return err
		}

		_, err = d.insertBookToAuthorStmt.Exec(bookID, authorID)
		if err != nil {
			return err
		}

		for _, s := range []string{a.FirstName, a.MiddleName, a.LastName, a.Nickname} {
			trgm := trigram.Extract(s)
			if inserted {
				trgmAuthorIndex.AddTrigrams(authorID, trgm)
			}
			trigrams = append(trigrams, trgm...)
		}
	}

	for _, a := range b.Translators {
		authorID, inserted, err := d.getOrInsertAuthor(a)
		if err != nil {
			return err
		}

		_, err = d.insertBookToTrStmt.Exec(bookID, authorID)
		if err != nil {
			return err
		}

		for _, s := range []string{a.FirstName, a.MiddleName, a.LastName, a.Nickname} {
			trgm := trigram.Extract(s)
			if inserted {
				trgmAuthorIndex.AddTrigrams(authorID, trgm)
			}
			trigrams = append(trigrams, trgm...)
		}
	}

	for _, s := range b.Sequences {
		seqID, inserted, err := d.getOrInsertSequence(s.Name)
		if err != nil {
			return err
		}

		_, err = d.insertBookToSeqStmt.Exec(bookID, seqID, s.Number)
		if err != nil {
			return err
		}

		trgm := trigram.Extract(s.Name)
		trigrams = append(trigrams, trgm...)
		if inserted {
			trgmSequenceIndex.AddTrigrams(seqID, trgm)
		}
	}

	trgmBookIndex.AddTrigrams(bookID, trigrams)
	trgmBookIndex.Add(bookID, b.Title)

	return nil
}
