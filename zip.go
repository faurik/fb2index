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
	"archive/zip"
	"compress/flate"
	"hash/crc32"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type book struct {
	Archive          string
	Filename         string
	Offset           int64
	CompressedSize   int64 `db:"compressed_size"`
	UncompressedSize int64 `db:"uncompressed_size"`
	fb2desc
	CRC32 uint32
	ID    uint32
	// Size and Mtime are the archive's cheap signature (size in bytes,
	// modification time as Unix nanoseconds) recorded in indexed_files
	// after the book rows are inserted successfully.
	Size  int64
	Mtime int64
}

type readCloser struct {
	io.Reader
	io.Closer
}

func (b *book) Open() (*readCloser, bool, error) {
	f, err := os.Open(b.Archive)
	if err != nil {
		return nil, false, err
	}
	if strings.HasSuffix(b.Archive, ".fb2") {
		return &readCloser{f, f}, false, nil
	}

	sr := io.NewSectionReader(f, b.Offset, b.CompressedSize)

	return &readCloser{sr, f}, true, nil
}

func (b *book) OpenDeflate() (*readCloser, error) {
	r, compressed, err := b.Open()
	if err != nil {
		return nil, err
	}

	var fr io.ReadCloser = r
	if compressed {
		fr = flate.NewReader(r)
	}

	return &readCloser{fr, r.Closer}, nil
}

func indexZIP(name string, results chan<- book) error {
	fi, err := os.Stat(name)
	if err != nil {
		return err
	}

	r, err := zip.OpenReader(name)
	if err != nil {
		return err
	}
	defer r.Close()

	jobs := make(chan *zip.File, *parallel)
	var wg sync.WaitGroup
	wg.Add(*parallel)
	for i := 0; i < *parallel; i++ {
		go func() {
			defer wg.Done()

			for f := range jobs {
				rc, err := f.Open()
				if err != nil {
					log.Printf("%s/%s: open: %v", name, f.Name, err)
					continue
				}

				desc, err := ParseDesc(rc)
				if err == ErrSkip {
					continue
				}
				if err != nil {
					log.Printf("%s/%s: FB2 description: %v", name, f.Name, err)
					continue
				}

				offset, _ := f.DataOffset()
				results <- book{
					Archive:          name,
					Filename:         f.Name,
					fb2desc:          *desc,
					Offset:           offset,
					CompressedSize:   int64(f.CompressedSize64),
					UncompressedSize: int64(f.UncompressedSize64),
					CRC32:            f.CRC32,
					Size:             fi.Size(),
					Mtime:            fi.ModTime().UnixNano(),
				}
			}
		}()
	}

	for _, f := range r.File {
		if f.Method == zip.Deflate {
			jobs <- f
		} else {
			log.Printf("%s/%s: unsupported compression method", name, f.Name)
		}
	}

	close(jobs)
	wg.Wait()

	return nil
}

func indexFB2(name string, results chan<- book) error {
	fi, err := os.Stat(name)
	if err != nil {
		log.Printf("%s: stat: %v", name, err)
		return err
	}
	rc, err := os.Open(name)
	if err != nil {
		log.Printf("%s: open: %v", name, err)
		return err
	}
	desc, err := ParseDesc(rc)
	if err == ErrSkip {
		return nil
	}
	if err != nil {
		log.Printf("%s: FB2 description: %v", name, err)
		return nil
	}
	content, err := io.ReadAll(rc)
	if err != nil {
		log.Printf("%s: read file: %v", name, err)
		return err
	}
	results <- book{
		Archive:          name,
		Filename:         filepath.Base(name),
		fb2desc:          *desc,
		Offset:           0,
		CompressedSize:   fi.Size(),
		UncompressedSize: fi.Size(),
		CRC32:            crc32.ChecksumIEEE(content),
		Size:             fi.Size(),
		Mtime:            fi.ModTime().UnixNano(),
	}
	return nil
}
