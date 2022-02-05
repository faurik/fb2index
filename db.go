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
	"errors"
	"fmt"
	"log"
	"time"

	mysql "github.com/go-sql-driver/mysql"
	"github.com/jmoiron/sqlx"
	sqlite3 "modernc.org/sqlite"
	sqlite3lib "modernc.org/sqlite/lib"

	"gitlab.com/opennota/fb2index/trigram"
	ini "gopkg.in/ini.v1"
)

var (
	db *sqlx.DB

	ErrNoRows         = sql.ErrNoRows
	ErrAlreadyIndexed = errors.New("already indexed")

	engine       int
	engineSqlite = 0
	engineMysql  = 1

	indexer         int
	indexerInternal = 10
	indexerLike     = 11
	indexerFulltext = 12
)

func buildTrigrams() {
	// Make trigram indexes from the existing data.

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
		log.Fatal(err)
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
		log.Fatal(err)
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
		log.Fatal(err)
	}
	for _, b := range books {
		trgmBookIndex.Add(b.ID, b.Title)

		var authorIDs []uint32
		var translatorIDs []uint32
		var sequenceIDs []uint32

		err := db.Select(&authorIDs, "SELECT author_id FROM book_authors WHERE book_id = ? ORDER BY author_id", b.ID)
		if err != nil {
			log.Fatal(err)
		}
		for _, id := range authorIDs {
			trgmBookIndex.AddTrigrams(b.ID, mAuthors[id])
		}

		err = db.Select(&translatorIDs, "SELECT author_id FROM book_translators WHERE book_id = ? ORDER BY author_id", b.ID)
		if err != nil {
			log.Fatal(err)
		}
		for _, id := range translatorIDs {
			trgmBookIndex.AddTrigrams(b.ID, mAuthors[id])
		}

		err = db.Select(&sequenceIDs, "SELECT sequence_id FROM book_sequences WHERE book_id = ? ORDER BY sequence_id", b.ID)
		if err != nil {
			log.Fatal(err)
		}
		for _, id := range sequenceIDs {
			trgmBookIndex.AddTrigrams(b.ID, mSequences[id])
		}
	}
}

//go:embed sql/sqlite_schema.sql
var sqliteSchema string

func initDB() {
	if *dataSource == "mysql" {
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
			tls       = mysqlIni.Section("MYSQL").Key("tls").MustInt(0)
			tlsSwitch string
		)
		if port != "" {
			host = fmt.Sprintf("%s:%s", host, port)
		}
		switch tls {
		case 0:
			tlsSwitch = ""
		case 1:
			tlsSwitch = "tls=true"
		case 2:
			tlsSwitch = "tls=skip-verify"
		}

		ldb, err := sqlx.Open("mysql", fmt.Sprintf("%s:%s@(%s)/fb2index?%s", user, password, host, tlsSwitch))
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

	if indexer == indexerInternal {
		buildTrigrams()
	}
}

func insertWorker(tx *sqlx.Tx, books <-chan book, done chan<- bool) {
	defer close(done)

	for book := range books {
		err := indexBook(tx, book)
		if err != nil {
			if err == ErrAlreadyIndexed {
				log.Printf("%s/%s: already indexed", book.Archive, book.Filename)
			} else {
				log.Printf("%s/%s: failed to add book: %v", book.Archive, book.Filename, err)
			}
		}
	}

	err := tx.Commit()
	if err != nil {
		log.Printf("Commit failed: %v", err)
		if err2 := tx.Rollback(); err2 != nil {
			log.Printf("Rollback failed: %v", err2)
		}
	}
}

func startInsertWorker() (chan<- book, <-chan bool) {
	tx := db.MustBegin()

	jobs := make(chan book, *parallel)
	done := make(chan bool)
	go insertWorker(tx, jobs, done)

	return jobs, done
}

func lastInsertID(tx *sqlx.Tx) (id uint32, err error) {
	if engine == engineMysql {
		err = tx.Get(&id, "SELECT LAST_INSERT_ID();")
	} else if engine == engineSqlite {
		err = tx.Get(&id, "SELECT last_insert_rowid()")
	}
	return
}

func getOrInsertGenre(tx *sqlx.Tx, g string) (id uint32, inserted bool, err error) {
	err = tx.Get(&id, "SELECT id FROM genres WHERE name = ?", g)
	if err != sql.ErrNoRows {
		return
	}

	_, err = tx.Exec("INSERT INTO genres (name, `desc`, meta) VALUES (?, '', '')", g)
	if err != nil {
		return
	}

	id, err = lastInsertID(tx)
	return id, err == nil, err
}

func getOrInsertAuthor(tx *sqlx.Tx, a author) (id uint32, inserted bool, err error) {
	err = tx.Get(&id, "SELECT id FROM authors WHERE last_name = ? AND first_name = ? AND middle_name = ? AND nickname = ?",
		a.LastName, a.FirstName, a.MiddleName, a.Nickname)
	if err != sql.ErrNoRows {
		return
	}

	_, err = tx.Exec("INSERT INTO authors (first_name, middle_name, last_name, nickname) VALUES (?, ?, ?, ?)",
		a.FirstName, a.MiddleName, a.LastName, a.Nickname)
	if err != nil {
		return
	}

	id, err = lastInsertID(tx)
	return id, err == nil, err
}

func getOrInsertSequence(tx *sqlx.Tx, name string) (id uint32, inserted bool, err error) {
	err = tx.Get(&id, "SELECT id FROM sequences WHERE name = ?", name)
	if err != sql.ErrNoRows {
		return
	}

	_, err = tx.Exec("INSERT INTO sequences (name) VALUES (?)", name)
	if err != nil {
		return
	}

	id, err = lastInsertID(tx)
	return id, err == nil, err
}

func indexBook(tx *sqlx.Tx, b book) error {
	_, err := tx.Exec("INSERT INTO books (title, lang, archive, filename, offset, compressed_size, uncompressed_size, crc32) VALUES (?, ?, ?, ?, ?, ?, ?, ?);",
		b.Title, b.Lang, b.Archive, b.Filename, b.Offset, b.CompressedSize, b.UncompressedSize, b.CRC32)
	if err != nil {
		if engine == engineMysql {
			if sqlErr, ok := err.(*mysql.MySQLError); ok && sqlErr.Number == 1062 {
				return ErrAlreadyIndexed
			}
		} else {
			if sqlErr, ok := err.(*sqlite3.Error); ok && sqlErr.Code() == sqlite3lib.SQLITE_CONSTRAINT {
				return ErrAlreadyIndexed
			}
		}
		return err
	}

	bookID, err := lastInsertID(tx)
	if err != nil {
		return err
	}

	var trigrams []trigram.T

	for _, g := range b.Genres {
		genreID, _, err := getOrInsertGenre(tx, g.Name)
		if err != nil {
			return err
		}

		if engine == engineMysql {
			_, err = tx.Exec("INSERT IGNORE INTO book_genres (book_id, genre_id) VALUES (?, ?)", bookID, genreID)
		} else if engine == engineSqlite {
			_, err = tx.Exec("INSERT OR IGNORE INTO book_genres (book_id, genre_id) VALUES (?, ?)", bookID, genreID)
		}
		if err != nil {
			return err
		}
	}

	for _, a := range b.Authors {
		authorID, inserted, err := getOrInsertAuthor(tx, a)
		if err != nil {
			return err
		}

		if engine == engineMysql {
			_, err = tx.Exec("INSERT IGNORE INTO book_authors (book_id, author_id) VALUES (?, ?)", bookID, authorID)
		} else if engine == engineSqlite {
			_, err = tx.Exec("INSERT OR IGNORE INTO book_authors (book_id, author_id) VALUES (?, ?)", bookID, authorID)
		}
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
		authorID, inserted, err := getOrInsertAuthor(tx, a)
		if err != nil {
			return err
		}

		if engine == engineMysql {
			_, err = tx.Exec("INSERT IGNORE INTO book_translators (book_id, author_id) VALUES (?, ?)", bookID, authorID)
		} else if engine == engineSqlite {
			_, err = tx.Exec("INSERT OR IGNORE INTO book_translators (book_id, author_id) VALUES (?, ?)", bookID, authorID)
		}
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
		seqID, inserted, err := getOrInsertSequence(tx, s.Name)
		if err != nil {
			return err
		}

		if engine == engineMysql {
			_, err = tx.Exec("INSERT IGNORE INTO book_sequences (book_id, sequence_id, number) VALUES (?, ?, ?)", bookID, seqID, s.Number)
		} else if engine == engineSqlite {
			_, err = tx.Exec("INSERT OR IGNORE INTO book_sequences (book_id, sequence_id, number) VALUES (?, ?, ?)", bookID, seqID, s.Number)
		}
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
