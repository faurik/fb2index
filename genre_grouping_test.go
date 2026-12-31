package main

import (
	"bytes"
	"regexp"
	"strings"
	"testing"

	"golang.org/x/text/language"
)

func TestGenreIndexGrouping(t *testing.T) {
	bundle, err := NewBundle(language.Russian)
	if err != nil {
		t.Fatal(err)
	}
	loc := NewLocalizer(bundle, language.Russian)

	// Mirrors the demo DB shape: a leading run of genres with empty
	// Meta, then several Meta groups (sorted by meta, desc, name).
	genres := []genre{
		{ID: 1, Name: "105", BookCount: 1},
		{ID: 2, Name: "adv_all", BookCount: 2},
		{ID: 3, Name: "sci_fi", BookCount: 10},
		{ID: 4, Name: "детектив", Desc: "Детективы", Meta: "DETEK", BookCount: 5},
		{ID: 5, Name: "boevik", Desc: "Боевик", Meta: "DETEK", BookCount: 3},
		{ID: 6, Name: "classics", Desc: "Классика", Meta: "KLASS", BookCount: 8},
	}

	var buf bytes.Buffer
	err = templates["genre_index"].ExecuteTemplate(&buf, "main", struct {
		I18n   *Localizer
		Genres []genre
	}{loc, genres})
	if err != nil {
		t.Fatal(err)
	}
	out := buf.String()

	tiles := strings.Count(out, `class="genre-tile"`)
	opens := strings.Count(out, `<div class="genres-grid">`)
	closes := strings.Count(out, "</div>")
	metaHeads := strings.Count(out, `class="genre-meta"`)

	t.Logf("tiles=%d grid-opens=%d closes=%d meta-heads=%d", tiles, opens, closes, metaHeads)

	if tiles != len(genres) {
		t.Errorf("expected %d tiles, got %d", len(genres), tiles)
	}
	if opens != 3 { // empty-meta group + DETEK + KLASS
		t.Errorf("expected 3 .genres-grid opens, got %d", opens)
	}
	if metaHeads != 2 { // empty-meta group has no heading
		t.Errorf("expected 2 .genre-meta headings, got %d", metaHeads)
	}

	// Every tile must live inside a div: scan the body tracking all div
	// open/close tags and flag any tile rendered at depth 0.
	divRe := regexp.MustCompile(`<div\b|</div>`)
	depth := 0
	tilesOutside := 0
	pos := 0
	for {
		loc := divRe.FindStringIndex(out[pos:])
		if loc == nil {
			break
		}
		start := pos + loc[0]
		end := pos + loc[1]
		seg := out[pos:start]
		// seg sits at the current depth; adjust only after examining it.
		if strings.Contains(seg, `class="genre-tile"`) && depth == 0 {
			tilesOutside++
		}
		if strings.HasPrefix(out[start:end], "<div") {
			depth++
		} else {
			depth--
		}
		pos = end
	}
	if tail := out[pos:]; strings.Contains(tail, `class="genre-tile"`) && depth == 0 {
		tilesOutside++
	}
	if tilesOutside > 0 {
		t.Errorf("%d tiles rendered outside any div wrapper", tilesOutside)
	}
	if depth != 0 {
		t.Errorf("div depth ended at %d, expected 0 (unbalanced tags)", depth)
	}
}
