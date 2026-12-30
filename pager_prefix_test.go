package main

import (
	"bytes"
	"html/template"
	"strings"
	"testing"

	"golang.org/x/text/language"
)

// The pager builds links from .Prefix, joining with ?page= or &page=
// depending on whether the prefix already has a query.
func TestPagerPrefix(t *testing.T) {
	bundle, err := NewBundle(language.English)
	if err != nil {
		t.Fatal(err)
	}
	loc := NewLocalizer(bundle, language.English)

	render := func(prefix string) string {
		tmpl := template.Must(template.New("x").Funcs(funcs).Parse(
			pager + `{{ define "run" }}{{ template "pager" . }}{{ end }}`))
		var buf bytes.Buffer
		err := tmpl.ExecuteTemplate(&buf, "run", struct {
			I18n       *Localizer
			Prefix     string
			PageNumber int
			TotalPages int
		}{loc, prefix, 2, 5})
		if err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}

	out := render("b")
	if !strings.Contains(out, `href="./b?page=1"`) || !strings.Contains(out, `href="./b?page=3"`) {
		t.Errorf("plain prefix links wrong:\n%s", out)
	}

	out = render("g?id=7")
	if !strings.Contains(out, `href="./g?id=7&amp;page=1"`) || !strings.Contains(out, `href="./g?id=7&amp;page=3"`) {
		t.Errorf("query prefix links wrong:\n%s", out)
	}
}
