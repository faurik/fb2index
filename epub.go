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
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	cli "github.com/urfave/cli/v3"

	"github.com/faurik/fb2cng/v2/common"
	"github.com/faurik/fb2cng/v2/config"
	"github.com/faurik/fb2cng/v2/convert"
	"github.com/faurik/fb2cng/v2/state"
)

// convertBookFB2 extracts the book's FB2 content to a temporary file,
// converts it to EPUB in-process with the bundled fb2cng library and
// returns the path of the produced EPUB file. The temporary FB2 file is
// always removed; the caller must remove the returned EPUB file when done
// with it.
func convertBookFB2(b *book) (string, error) {
	// fb2cng reads its source from the filesystem (a plain .fb2 file or a
	// zip archive), so materialize the book content first. OpenDeflate
	// transparently handles both plain FB2 files and deflated entries
	// stored inside FB2 zip archives.
	src, err := os.CreateTemp("", "fb2index-*.fb2")
	if err != nil {
		return "", fmt.Errorf("unable to create temporary fb2 file: %w", err)
	}
	srcName := src.Name()
	defer os.Remove(srcName)

	rc, err := b.OpenDeflate()
	if err != nil {
		src.Close()
		return "", fmt.Errorf("unable to open book content: %w", err)
	}
	if _, err := io.Copy(src, rc); err != nil {
		src.Close()
		rc.Close()
		return "", fmt.Errorf("unable to save book content: %w", err)
	}
	if err := rc.Close(); err != nil {
		src.Close()
		return "", fmt.Errorf("unable to close book content: %w", err)
	}
	if err := src.Close(); err != nil {
		return "", fmt.Errorf("unable to save book content: %w", err)
	}

	// fb2cng writes its output to a file path, so pre-create the destination
	// (conversion overwrites it).
	out, err := os.CreateTemp("", "fb2index-*.epub")
	if err != nil {
		return "", fmt.Errorf("unable to create temporary epub file: %w", err)
	}
	outName := out.Name()
	if err := out.Close(); err != nil {
		os.Remove(outName)
		return "", fmt.Errorf("unable to create temporary epub file: %w", err)
	}

	if err := fbcConvert(srcName, outName); err != nil {
		os.Remove(outName)
		return "", err
	}

	return outName, nil
}

// fbcConvert runs a single in-process fb2cng conversion of the FB2 file at
// srcName to EPUB 3 at outName. It mirrors the environment bootstrap of
// fb2cng's own cmd/fbc (default configuration, console logger), adapted for
// running inside a server: log files are disabled so nothing is written to
// the working directory, and console logging is silenced because fb2index
// reports conversion failures itself.
func fbcConvert(srcName, outName string) error {
	ctx := state.ContextWithEnv(context.Background())
	env := state.EnvFromContext(ctx)

	cfg, err := config.LoadConfiguration("")
	if err != nil {
		return fmt.Errorf("unable to prepare configuration: %w", err)
	}
	cfg.Logging.FileLogger.DestinationTemplate = ""
	cfg.Logging.FileLogger.PanicDestinationTemplate = ""
	cfg.Logging.ConsoleLogger.Level = "none"
	env.Cfg = cfg

	if err := cfg.ResolveArtifactTemplates(config.ArtifactTemplateValues{
		Started:   env.Started(),
		Command:   "convert",
		Format:    common.OutputFmtEpub3,
		Source:    srcName,
		OutputDir: filepath.Dir(outName),
	}); err != nil {
		return fmt.Errorf("unable to prepare artifact paths: %w", err)
	}
	if env.Log, err = cfg.Logging.Prepare(nil); err != nil {
		return fmt.Errorf("unable to prepare logs: %w", err)
	}
	defer env.Log.Sync()

	// Synthesize the "convert" subcommand with the flags convert.Run reads,
	// as done by fb2cng's command line parser.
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

	args := []string{"fb2index", srcName, "--to", common.OutputFmtEpub3.String(), "--output-file", outName, "--overwrite"}
	if err := cmd.Run(ctx, args); err != nil {
		return fmt.Errorf("unable to convert book to epub: %w", err)
	}

	return nil
}
