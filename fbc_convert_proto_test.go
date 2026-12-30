//go:build fbc

// Prototype and helper tests for in-process fb2cng conversion. This file is
// excluded from normal builds and tests; run it with:
//
//	go test -tags fbc -run 'TestFb2cngConvert|TestConvertBookFB2|TestBookDownloadEPUB' -v .
//
// It bootstraps fb2cng's environment the same way cmd/fbc's
// initializeAppContext does (default configuration, console logger),
// synthesizes the "convert" subcommand as a cli.Command, and invokes
// convert.Run in-process, writing the result to an explicit output file.
package main

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	cli "github.com/urfave/cli/v3"

	"github.com/faurik/fb2cng/v2/common"
	"github.com/faurik/fb2cng/v2/config"
	"github.com/faurik/fb2cng/v2/convert"
	"github.com/faurik/fb2cng/v2/state"
)

func TestFb2cngConvert(t *testing.T) {
	src, err := filepath.Abs(filepath.Join("testdata", "unzipped", "example.fb2"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(src); err != nil {
		t.Skipf("test fb2 not available: %v", err)
	}

	outDir := t.TempDir()
	out := filepath.Join(outDir, "example.epub")

	// Bootstrap environment exactly like fb2cng's initializeAppContext:
	// default configuration, artifact path resolution, console logger.
	ctx := state.ContextWithEnv(context.Background())
	env := state.EnvFromContext(ctx)

	cfg, err := config.LoadConfiguration("")
	if err != nil {
		t.Fatalf("unable to prepare configuration: %v", err)
	}
	// The default configuration logs to files in the working directory
	// ("fbc.log", "fbc-panic.log"). For in-process use disable file logging;
	// otherwise every conversion would drop log files into the server's CWD.
	cfg.Logging.FileLogger.DestinationTemplate = ""
	cfg.Logging.FileLogger.PanicDestinationTemplate = ""
	env.Cfg = cfg
	if err := cfg.ResolveArtifactTemplates(config.ArtifactTemplateValues{
		Started:   env.Started(),
		Command:   "convert",
		Format:    common.OutputFmtEpub3,
		Source:    src,
		OutputDir: outDir,
	}); err != nil {
		t.Fatalf("unable to prepare artifact paths: %v", err)
	}
	if env.Log, err = cfg.Logging.Prepare(nil); err != nil {
		t.Fatalf("unable to prepare logs: %v", err)
	}
	defer env.Log.Sync()

	// Synthesize the "convert" subcommand with the same flags the real CLI
	// defines, so convert.Run can read them all.
	cmd := &cli.Command{
		Name: "convert",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "config"},
			&cli.StringFlag{Name: "to", Value: common.OutputFmtEpub3.String()},
			&cli.BoolFlag{Name: "ebook"},
			&cli.StringFlag{Name: "asin"},
			&cli.StringFlag{Name: "compression"},
			&cli.BoolFlag{Name: "no-cover"},
			&cli.StringFlag{Name: "output-file"},
			&cli.BoolFlag{Name: "nodirs"},
			&cli.BoolFlag{Name: "overwrite"},
			&cli.StringFlag{Name: "force-zip-cp"},
		},
		Action: convert.Run,
	}

	args := []string{"fbc", src, "--to", common.OutputFmtEpub3.String(), "--output-file", out, "--overwrite"}
	if err := cmd.Run(ctx, args); err != nil {
		t.Fatalf("conversion failed: %v", err)
	}

	// The produced file must be a valid epub (zip with container.xml).
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("unable to read output: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("output file is empty")
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("output is not a valid zip/epub: %v", err)
	}
	var haveContainer bool
	for _, f := range zr.File {
		if f.Name == "META-INF/container.xml" {
			haveContainer = true
		}
	}
	if !haveContainer {
		t.Fatal("epub is missing META-INF/container.xml")
	}
	t.Logf("converted %d bytes, %d entries", len(data), len(zr.File))
}

// TestConvertBookFB2 exercises the epub.go helper end to end: book content
// read via OpenDeflate, in-process conversion, epub file returned to caller.
func TestConvertBookFB2(t *testing.T) {
	b := &book{}
	b.Archive, _ = filepath.Abs(filepath.Join("testdata", "unzipped", "example.fb2"))
	if _, err := os.Stat(b.Archive); err != nil {
		t.Skipf("test fb2 not available: %v", err)
	}

	out, err := convertBookFB2(b)
	if err != nil {
		t.Fatalf("convertBookFB2: %v", err)
	}
	defer os.Remove(out)

	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("unable to read output: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("output file is empty")
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("output is not a valid zip/epub: %v", err)
	}
	var haveContainer bool
	for _, f := range zr.File {
		if f.Name == "META-INF/container.xml" {
			haveContainer = true
		}
	}
	if !haveContainer {
		t.Fatal("epub is missing META-INF/container.xml")
	}
	t.Logf("converted %d bytes, %d entries", len(data), len(zr.File))
}

// TestBookDownloadEPUB exercises the http.go handler path: converted file
// served with epub content type and attachment disposition.
func TestBookDownloadEPUB(t *testing.T) {
	b := &book{}
	b.Archive, _ = filepath.Abs(filepath.Join("testdata", "unzipped", "example.fb2"))
	b.ID = 42
	if _, err := os.Stat(b.Archive); err != nil {
		t.Skipf("test fb2 not available: %v", err)
	}

	epubPath, err := convertBookFB2(b)
	if err != nil {
		t.Fatalf("convertBookFB2: %v", err)
	}
	defer os.Remove(epubPath)

	rec := httptest.NewRecorder()
	if err := bookDownloadEPUB(rec, epubPath, b); err != nil {
		t.Fatalf("bookDownloadEPUB: %v", err)
	}
	resp := rec.Result()
	defer resp.Body.Close()

	if got := resp.Header.Get("Content-Type"); got != "application/epub+zip" {
		t.Errorf("Content-Type = %q, want application/epub+zip", got)
	}
	if got := resp.Header.Get("Content-Disposition"); got != `attachment; filename="42.epub"` {
		t.Errorf("Content-Disposition = %q, want attachment with book id", got)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if len(body) < 2 || body[0] != 'P' || body[1] != 'K' {
		t.Fatal("response body is not a zip/epub")
	}
	if got := resp.Header.Get("Content-Length"); got != fmt.Sprint(len(body)) {
		t.Errorf("Content-Length = %q, want %d", got, len(body))
	}
}
