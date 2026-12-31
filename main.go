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
	"flag"
	"fmt"
	"log"
	"os"
	"runtime"
	"strings"
	"time"

	"golang.org/x/text/language"
)

var (
	// version is stamped at build time via
	// -ldflags "-X main.version=<tag>" (see release.sh / CI workflows).
	version = "dev"

	dataSource        = flag.String("db", "file::memory:?cache=shared", "SQLite/MySQL/PostgreSQL database. Pass \"mysql\" or \"postgres\" to use an external server. See README.ru.md for details")
	indexFile         = flag.String("idxfile", "", "Index file name to store (if it doesn't exist) or load")
	addr              = flag.String("http", "127.0.0.1:8080", "HTTP service [address][:port]")
	recursive         = flag.Bool("r", false, "Recursively search for .zip files")
	reindex           = flag.Bool("reindex", false, "Re-index all files from scratch, deleting their existing rows first")
	parallel          = flag.Int("j", runtime.NumCPU(), "Number of parallel jobs")
	languages         = flag.String("l", "", "Comma-separated languages (default: all)")
	allowAllLanguages = flag.Bool("a", false, "Accept all language codes, even invalid ones (non-lowercase, more than 2 letters etc.)")

	booksPerPage     = flag.Int("bpp", 50, "Books per page")
	authorsPerPage   = flag.Int("app", 50, "Authors per page")
	sequencesPerPage = flag.Int("spp", 50, "Sequences per page")

	cssPath = flag.String("css", "", "Use CSS file")

	indexerVariant = flag.String("indexer", "internal", "How search works. Possible value: internal, like")

	showVersion = flag.Bool("version", false, "Print version and exit")

	allowedLanguages []string

	indexed int
)

func isRegular(fi os.FileInfo) bool {
	return fi.Mode()&os.ModeType == 0
}

func main() {
	flag.Usage = func() {
		w := flag.CommandLine.Output()
		_, _ = fmt.Fprintf(w, "Usage: fb2index [options] [file1 file2 ... fileN]\n")
		flag.PrintDefaults()
	}
	log.SetFlags(0)
	flag.Parse()
	if *showVersion {
		_, _ = fmt.Fprintln(os.Stdout, "fb2index", version)
		return
	}
	if *languages != "" {
		allowedLanguages = strings.Split(*languages, ",")
	}

	switch *indexerVariant {
	case "like":
		indexerType = indexerLike
	case "fulltext":
		indexerType = indexerFulltext
	default:
		indexerType = indexerInternal
	}

	var err error
	if i18nBundle, err = NewBundle(language.Russian); err != nil {
		log.Fatalln("failed to load i18n bundle:", err)
	}

	initDB()
	jobs := make(chan book, *parallel)
	indexer := NewIndexer(jobs)

	index := func(name string) {
		start := time.Now()
		var err error
		if strings.HasSuffix(name, ".zip") {
			err = indexZIP(name, jobs)
		}
		if strings.HasSuffix(name, ".fb2") {
			err = indexFB2(name, jobs)
		}
		if err != nil {
			log.Printf("%s: open: %v", name, err)
		} else {
			log.Printf("Indexed %s in %v\n", name, time.Since(start))
			indexed++
		}
	}

	start := time.Now()

	// Collect all indexable files up front with their cheap signatures
	// (size + mtime) and compare them against the state stored by the
	// previous run; only new and changed files are indexed below.
	files := collectFileStats(flag.Args(), *recursive)

	state, err := loadIndexedFiles()
	if err != nil {
		log.Printf("failed to load indexing state: %v", err)
		state = make(map[string]indexedFile)
	}
	changes := classifyFiles(files, state)

	// -reindex: full wipe-and-refill. Every collected file is treated as
	// changed, so its old rows are deleted and the file is re-parsed;
	// files never indexed simply have no rows to delete. This refreshes
	// metadata and repairs the index without growing the book count.
	if *reindex {
		log.Printf("reindex requested: re-indexing all %d collected file(s) from scratch", len(files))
		all := make([]fileStat, 0, len(files))
		all = append(all, changes.New...)
		all = append(all, changes.Changed...)
		all = append(all, changes.Unchanged...)
		changes.New = nil
		changes.Changed = all
		changes.Unchanged = nil
	}

	log.Printf("%d file(s): %d new, %d changed, %d unchanged, %d removed",
		len(files), len(changes.New), len(changes.Changed), len(changes.Unchanged), len(changes.Removed))

	// For changed archives, remove their old rows first (there are no
	// cascade foreign keys, so deleteIndexedArchive cleans up the link
	// tables too), then rebuild the trigram indexes from the database so
	// that deleted books don't linger in them.
	rebuilt := false
	for _, f := range changes.Changed {
		if err := deleteIndexedArchive(f.Path); err != nil {
			log.Printf("%s: failed to remove old rows: %v", f.Path, err)
			continue
		}
		rebuilt = true
	}

	// Files that disappeared from disk: remove their rows from the DB and
	// the state table. Shared genres/authors/sequences are left alone —
	// other books may still use them. A state path that still exists on
	// disk but wasn't collected this run (e.g. because a different subset
	// of paths was scanned) is kept.
	for _, path := range changes.Removed {
		if _, err := os.Stat(path); err == nil {
			continue
		} else if !os.IsNotExist(err) {
			log.Printf("%s: stat: %v", path, err)
			continue
		}
		if err := deleteIndexedArchive(path); err != nil {
			log.Printf("%s: failed to remove rows: %v", path, err)
			continue
		}
		if err := removeIndexedFileState(path); err != nil {
			log.Printf("%s: failed to remove state row: %v", path, err)
			continue
		}
		rebuilt = true
		log.Printf("%s: removed (no longer exists)", path)
	}
	initTrigrams(rebuilt)

	// Index only new and changed files; unchanged ones are skipped.
	for _, f := range changes.New {
		index(f.Path)
	}
	for _, f := range changes.Changed {
		index(f.Path)
	}

	close(jobs)
	<-indexer.Done()
	_ = indexer.Close()

	log.Printf("Indexed %d file(s) in %v", indexed, time.Since(start))
	if indexerType == indexerInternal && *indexFile != "" && (indexed > 0 || rebuilt) {
		if err := saveTrigrams(); err != nil {
			log.Print(err)
		}
	}
	log.Printf("Server listening on %s", *addr)
	listenAndServe()
}
