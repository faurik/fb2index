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
	_ "embed"
	"fmt"
	"html/template"
	"strings"
	"unicode"
)

var (
	templates = make(map[string]*template.Template)

	templateSources = map[string]string{
		"book_index":     bookIndexTmpl,
		"genre_index":    genreIndexTmpl,
		"author_index":   authorIndexTmpl,
		"sequence_index": sequenceIndexTmpl,
		"book":           bookTmpl,
		"book_read":      bookReadTmpl,
		"genre":          genreTmpl,
		"author":         authorTmpl,
		"sequence":       sequenceTmpl,
		"search":         searchTmpl,
	}
)

var funcs = template.FuncMap{
	"inc": func(n int) int { return n + 1 },
	"dec": func(n int) int { return n - 1 },
	"hasquery": func(s string) bool {
		return strings.Contains(s, "?")
	},
	"prmeta": func(genres []genre, index int) string {
		if index == 0 {
			return ""
		}
		return genres[index-1].Meta
	},
	"hrsize": func(size int64) string {
		// TODO: localize Гб/Мб/Кб/б below
		switch {
		case size > 1073741824:
			return fmt.Sprintf("%.1f Гб", float64(size)/1073741824)
		case size > 1048576:
			return fmt.Sprintf("%.1f Мб", float64(size)/1048576)
		case size > 1024:
			return fmt.Sprintf("%d Кб", size/1024)
		default:
			return fmt.Sprintf("%d б", size)
		}
	},
	"args": func(values ...interface{}) []interface{} {
		return values
	},
	// monogram builds a two-letter avatar from the first letters of
	// the given name parts, e.g. "Лев Толстой" -> "ЛТ". It falls back
	// to the nickname when all name parts are empty, and to "?" when
	// nothing is known about the author at all.
	"monogram": func(names ...string) string {
		var initials []rune
		for _, name := range names {
			name = strings.TrimSpace(name)
			if name == "" {
				continue
			}
			initials = append(initials, unicode.ToUpper([]rune(name)[0]))
			if len(initials) == 2 {
				break
			}
		}
		if len(initials) == 0 {
			return "?"
		}
		return string(initials)
	},
	// seqnum returns the position of the sequence with the given ID
	// inside a book's sequence list (0 when the book isn't in it).
	"seqnum": func(seqs []sequence, id uint32) int {
		for _, s := range seqs {
			if s.ID == id {
				return s.Number
			}
		}
		return 0
	},
}

func mustParse(data ...string) *template.Template {
	var root *template.Template
	for i, s := range data {
		name := fmt.Sprint(i)
		var t *template.Template
		if root == nil {
			root = template.New(name)
			t = root
		} else {
			t = root.New(name)
		}
		_, err := t.Funcs(funcs).Parse(s)
		if err != nil {
			panic(err)
		}
	}
	return root
}

func init() {
	for name, source := range templateSources {
		if name == "book_index" || name == "author_index" || name == "sequence_index" || name == "genre" {
			templates[name] = mustParse(source, pager, base)
		} else {
			templates[name] = mustParse(source, base)
		}
	}
}

//go:embed bookmarks.js
var bookmarksjs string

//go:embed style.css
var stylecss string

//go:embed design.css
var designcss string

var base = `
{{ define "base" }}
<!DOCTYPE html>
<html>
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>{{ template "title" . }}</title>
  <style>` + designcss + stylecss + `
    {{ template "styles" }}
  </style>
  <link rel="stylesheet" type="text/css" href="./external.css">
  <script>
    (function () {
      try {
        if (localStorage.getItem('fb2index-theme') === 'light') {
          document.documentElement.setAttribute('data-theme', 'light');
        }
        if (localStorage.getItem('fb2index-view') === 'list') {
          document.documentElement.setAttribute('data-view', 'list');
        }
        var rt = localStorage.getItem('fb2index-reader-theme');
        if (rt === 'dark' || rt === 'light' || rt === 'sepia') {
          document.documentElement.setAttribute('data-rtheme', rt);
        }
        var rfs = parseInt(localStorage.getItem('fb2index-reader-fs'), 10);
        if (rfs >= 14 && rfs <= 28) {
          document.documentElement.style.setProperty('--reader-fs', rfs + 'px');
        }
      } catch (e) {}
    })();
    function toggleNav(e) {
      if (e) {
        e.preventDefault();
      }
      document.body.classList.toggle('nav-open');
    }
    function toggleTheme() {
      var root = document.documentElement;
      var isLight = root.getAttribute('data-theme') === 'light';
      if (isLight) {
        root.removeAttribute('data-theme');
      } else {
        root.setAttribute('data-theme', 'light');
      }
      try {
        localStorage.setItem('fb2index-theme', isLight ? 'dark' : 'light');
      } catch (e) {}
    }
    function setView(v) {
      var root = document.documentElement;
      if (v === 'list') {
        root.setAttribute('data-view', 'list');
      } else {
        root.removeAttribute('data-view');
      }
      try {
        localStorage.setItem('fb2index-view', v);
      } catch (e) {}
      syncViewButtons();
    }
    function syncViewButtons() {
      var view = document.documentElement.getAttribute('data-view') === 'list' ? 'list' : 'grid';
      var buttons = document.querySelectorAll('.view-switch .view-btn');
      for (var i = 0; i < buttons.length; i++) {
        var active = buttons[i].getAttribute('data-view') === view;
        buttons[i].classList.toggle('active', active);
        buttons[i].setAttribute('aria-pressed', active ? 'true' : 'false');
      }
    }
    document.addEventListener('DOMContentLoaded', function () {
      syncViewButtons();
      var current = location.pathname.replace(/\/+$/, '');
      var links = document.querySelectorAll('.sidebar-nav a[href]');
      for (var i = 0; i < links.length; i++) {
        var href = links[i].getAttribute('href');
        if (!href || href === '#') continue;
        try {
          var u = new URL(href, location.href);
          var p = u.pathname.replace(/\/+$/, '');
          if (p === current) links[i].classList.add('active');
        } catch (e) {}
      }
    });
    {{ template "scripts" . }}
    ` + bookmarksjs + `
  </script>
</head>
<body>
  <div class="app">
    <aside class="sidebar">
      <a class="brand" href="./b">
        <svg class="brand-icon" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M2 3h6a4 4 0 0 1 4 4v14a3 3 0 0 0-3-3H2z"></path><path d="M22 3h-6a4 4 0 0 0-4 4v14a3 3 0 0 1 3-3h7z"></path></svg>
        <span class="brand-name">fb2index</span>
      </a>
      <nav class="sidebar-nav">
        <a class="nav-item" href="./b">
          <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M2 3h6a4 4 0 0 1 4 4v14a3 3 0 0 0-3-3H2z"></path><path d="M22 3h-6a4 4 0 0 0-4 4v14a3 3 0 0 1 3-3h7z"></path></svg>
          <span>{{- $.I18n.Tr "Книги" -}}</span>
        </a>
        <a class="nav-item" href="./g">
          <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M20.59 13.41l-7.17 7.17a2 2 0 0 1-2.83 0L2 12V2h10l8.59 8.59a2 2 0 0 1 0 2.83z"></path><line x1="7" y1="7" x2="7.01" y2="7"></line></svg>
          <span>{{- $.I18n.Tr "Жанры" -}}</span>
        </a>
        <a class="nav-item" href="./a">
          <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M20 21v-2a4 4 0 0 0-4-4H8a4 4 0 0 0-4 4v2"></path><circle cx="12" cy="7" r="4"></circle></svg>
          <span>{{- $.I18n.Tr "Авторы" -}}</span>
        </a>
        <a class="nav-item" href="./s">
          <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><polygon points="12 2 2 7 12 12 22 7 12 2"></polygon><polyline points="2 17 12 22 22 17"></polyline><polyline points="2 12 12 17 22 12"></polyline></svg>
          <span>{{- $.I18n.Tr "Серии" -}}</span>
        </a>
        <a class="nav-item" id="bookmarks-nav" href="#" onclick="toggleBookmarks(event)">
          <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M19 21l-7-5-7 5V5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2z"></path></svg>
          <span>{{- $.I18n.Tr "Закладки" -}}</span>
        </a>
      </nav>
    </aside>
    <div class="nav-backdrop" onclick="toggleNav(event)"></div>
    <div class="main-wrap">
      <header class="main-header">
        <button type="button" class="nav-toggle" onclick="toggleNav(event)" aria-label="{{ $.I18n.Tr "Меню" }}">
          <svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" aria-hidden="true"><line x1="3" y1="6" x2="21" y2="6"></line><line x1="3" y1="12" x2="21" y2="12"></line><line x1="3" y1="18" x2="21" y2="18"></line></svg>
        </button>
        <form class="global-search" action="./search" method="post" role="search">
          <svg class="search-icon" width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><circle cx="11" cy="11" r="8"></circle><line x1="21" y1="21" x2="16.65" y2="16.65"></line></svg>
          <input type="text" name="query" placeholder="{{ $.I18n.Tr "Искать книги, авторов и серии" }}" aria-label="{{ $.I18n.Tr "Искать книги, авторов и серии" }}">
          <button type="submit">{{ $.I18n.Tr "Искать" }}</button>
        </form>
        <button type="button" class="theme-toggle" onclick="toggleTheme()" aria-label="{{ $.I18n.Tr "Переключить тему" }}">
          <svg class="icon-sun" width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><circle cx="12" cy="12" r="5"></circle><line x1="12" y1="1" x2="12" y2="3"></line><line x1="12" y1="21" x2="12" y2="23"></line><line x1="4.22" y1="4.22" x2="5.64" y2="5.64"></line><line x1="18.36" y1="18.36" x2="19.78" y2="19.78"></line><line x1="1" y1="12" x2="3" y2="12"></line><line x1="21" y1="12" x2="23" y2="12"></line><line x1="4.22" y1="19.78" x2="5.64" y2="18.36"></line><line x1="18.36" y1="5.64" x2="19.78" y2="4.22"></line></svg>
          <svg class="icon-moon" width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z"></path></svg>
        </button>
      </header>
      <nav class="pager-nav">
        {{ template "pager" . }}
      </nav>
      <main>
        <h1>{{ template "title" . }}</h1>
        {{ template "main" . }}
      </main>
      <nav class="pager-nav">
        {{ template "pager" . }}
      </nav>
    </div>
    <div id="bookmarks" class="bm-drawer" aria-hidden="true">
      <div class="bm-backdrop" onclick="toggleBookmarks(event)"></div>
      <div class="bm-panel" role="dialog" aria-label="{{ $.I18n.Tr "Список закладок" }}">
        <div class="bm-head">
          <h2>{{- $.I18n.Tr "Список закладок" -}}</h2>
          <button type="button" class="bm-close" onclick="toggleBookmarks(event)" aria-label="{{ $.I18n.Tr "Закрыть" }}">
            <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><line x1="18" y1="6" x2="6" y2="18"></line><line x1="6" y1="6" x2="18" y2="18"></line></svg>
          </button>
        </div>
        <div id="bookmarks_content" class="bookmarks"></div>
      </div>
    </div>
  </div>
</body>
</html>
{{ end }}
{{ define "book_genres" }}
  {{ $I18n := index . 0 }}
  {{ $Genres := (index . 1).Genres }}
  {{ if $Genres }}
    <div class="book-genres">
      <span class="text-genres">{{ $I18n.TrPluralize "Жанр" (len $Genres) }}:</span>
        {{ range $Genres }}
          <span class="book-genre">
            <a class="genre-link" href="./g?id={{ .ID }}">
              {{ if .Desc }}{{ .Desc }}{{ else }}{{ .Name }}{{ end }}</a>
          </span>
        {{ end }}
    </div>
  {{ end }}
{{ end }}
{{ define "book_authors" }}
  {{ $I18n := index . 0 }}
  {{ $Authors := (index . 1).Authors }}
  {{ if $Authors }}
    <div class="book-authors">
        <span class="text-authors">{{ $I18n.TrPluralize "Автор" (len $Authors) }}:</span>
        {{ range $Authors }}
          <span class="book-author">
            <a class="author-link" href="./a?id={{ .ID }}">
              {{ .FirstName }} {{ .MiddleName }} {{ .LastName }}{{ if .Nickname }}{{ if or .FirstName .LastName }} (aka {{ .Nickname }}){{ else }}{{ .Nickname }}{{ end }}{{ end }}</a>
          </span>
        {{ end }}
    </div>
  {{ end }}
{{ end }}
{{ define "book_translators" }}
  {{ $I18n := index . 0 }}
  {{ $Translators := (index . 1).Translators }}
  {{ if $Translators }}
    <div class="book-translators">
        <span class="text-translators">{{ $I18n.TrPluralize "Переводчик" (len $Translators) }}:</span>
        {{ range $Translators }}
          <span class="book-translator">
            <a class="author-link" href="./a?id={{ .ID }}">
              {{ .FirstName }} {{ .MiddleName }} {{ .LastName }}{{ if .Nickname }}{{ if or .FirstName .LastName }} (aka {{ .Nickname }}){{ else }}{{ .Nickname }}{{ end }}{{ end }}</a>
          </span>
        {{ end }}
    </div>
  {{ end }}
{{ end }}
{{ define "book_sequences" }}
  {{ $I18n := index . 0 }}
  {{ $Sequences := (index . 1).Sequences }}
  {{ if $Sequences }}
    <div class="book-sequences">
      <span class="text-series">{{ $I18n.TrPluralize "Серия" (len $Sequences) }}:</span>
        {{ range $Sequences }}
          <span class="book-sequence">
            <a class="sequence-link" href="./s?id={{ .ID }}">{{ .Name }}</a>{{ if .Number }}-{{ .Number }}{{ end }}
          </span>
        {{ end }}
    </div>
  {{ end }}
{{ end }}
{{ define "book_cover" }}
      <img class="book-cover" src="./cover?id={{ .ID }}" alt="" loading="lazy">
{{ end }}
{{ define "book_card" }}
  {{ $I18n := index . 0 }}
  {{ $Book := index . 1 }}
  {{ $SeqNum := 0 }}{{ if gt (len .) 2 }}{{ $SeqNum = index . 2 }}{{ end }}
    <div class="book-card">
      <a class="book-card-cover" href="./b?id={{ $Book.ID }}">
        <img class="book-cover" src="./cover?id={{ $Book.ID }}" alt="" loading="lazy">
      </a>
      <div class="book-card-body">
        <div class="book-title">
          {{ if $SeqNum }}<span class="number-in-sequence">{{ $SeqNum }}.</span> {{ end }}<a class="book-link" href="./b?id={{ $Book.ID }}">{{ $Book.Title }}</a>
        </div>
        {{ template "book_genres" args $I18n $Book }}
        {{ template "book_authors" args $I18n $Book }}
        {{ template "book_translators" args $I18n $Book }}
        {{ template "book_sequences" args $I18n $Book }}
      </div>
    </div>
{{ end }}
{{ define "author_monogram" }}
  {{ $A := . }}
  <span class="author-monogram" aria-hidden="true">{{ monogram $A.FirstName $A.LastName $A.MiddleName $A.Nickname }}</span>
{{ end }}
{{ define "book_count" }}
  {{ $I18n := index . 0 }}
  {{ $BookCount := (index . 1).BookCount }}
  <div class="num-books">
    <span class="text-num-books">{{ $I18n.Tr "Книг" }}:</span>
    <span class="book-count">{{ $BookCount }}</span>
  </div>
{{ end }}
{{ define "pager" }}{{ end }}
{{ define "styles" }}{{ end }}
{{ define "scripts" }}{{ end }}
`

var pager = `
{{ define "pager" }}
  {{ if gt .TotalPages 1 }}
    {{ $PrevPage := dec .PageNumber }}
    {{ $NextPage := inc .PageNumber }}
    <span class="text-pages">
      {{- $.I18n.Tr "Страницы" -}}:
    </span>
    {{ $Sep := "?" }}{{ if hasquery .Prefix }}{{ $Sep = "&" }}{{ end }}
    {{ if gt $PrevPage 1 }}
      <a class="first-page-link" href="./{{ .Prefix }}">{{ if gt (dec $PrevPage) 1 }}{{ $.I18n.Tr "Первая" }}{{ else }}1{{ end }}</a>
    {{ end }}
    {{ if gt (dec $PrevPage) 1 }}...{{ end }}
    {{ if ge $PrevPage 1 }}
      <a class="prev-page-link" href="./{{ .Prefix }}{{ $Sep }}page={{ $PrevPage }}">{{ $PrevPage }}</a>
    {{ end }}
    <span class="current-page-number">{{ .PageNumber }}</span>
    {{ if le $NextPage .TotalPages }}
      <a class="next-page-link" href="./{{ .Prefix }}{{ $Sep }}page={{ $NextPage }}">{{ $NextPage }}</a>
    {{ end }}
    {{ if lt (inc $NextPage) .TotalPages }}...{{ end }}
    {{ if lt $NextPage .TotalPages }}
    <a class="last-page-link" href="./{{ .Prefix }}{{ $Sep }}page={{ .TotalPages }}">{{ if lt (inc $NextPage) .TotalPages }}{{ $.I18n.Tr "Последняя" }}{{ else }}{{ .TotalPages }}{{ end }}</a>
    {{ end }}
  {{ end }}
{{ end }}
{{ define "prefix" }}{{ end }}
`

var bookIndexTmpl = `
{{ define "prefix" }}b{{ end }}
{{ define "title" }}{{ $.I18n.Tr "Книги" }}{{ end }}
{{ define "main" }}
  <div class="catalog-toolbar">
    {{ if .Genres }}
    <div class="genre-shortcuts">
      <a class="genre-chip active" href="./b">{{ $.I18n.Tr "Все книги" }}</a>
      {{ range .Genres }}
        <a class="genre-chip" href="./g?id={{ .ID }}">{{ if .Desc }}{{ .Desc }}{{ else }}{{ .Name }}{{ end }}<span class="genre-chip-count">{{ .BookCount }}</span></a>
      {{ end }}
    </div>
    {{ end }}
    <div class="view-switch">
      <button type="button" class="view-btn" data-view="grid" onclick="setView('grid')" aria-label="{{ $.I18n.Tr "Сетка" }}" title="{{ $.I18n.Tr "Сетка" }}">
        <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="3" y="3" width="7" height="7"></rect><rect x="14" y="3" width="7" height="7"></rect><rect x="14" y="14" width="7" height="7"></rect><rect x="3" y="14" width="7" height="7"></rect></svg>
      </button>
      <button type="button" class="view-btn" data-view="list" onclick="setView('list')" aria-label="{{ $.I18n.Tr "Список" }}" title="{{ $.I18n.Tr "Список" }}">
        <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><line x1="8" y1="6" x2="21" y2="6"></line><line x1="8" y1="12" x2="21" y2="12"></line><line x1="8" y1="18" x2="21" y2="18"></line><line x1="3" y1="6" x2="3.01" y2="6"></line><line x1="3" y1="12" x2="3.01" y2="12"></line><line x1="3" y1="18" x2="3.01" y2="18"></line></svg>
      </button>
    </div>
  </div>
  <div class="books">
    {{ range .Books }}
      {{ template "book_card" args $.I18n . }}
    {{ end }}
  </div>
{{ end }}
`

var genreIndexTmpl = `
{{ define "title" }}{{ $.I18n.Tr "Жанры" }}{{ end }}
{{ define "main" }}
  {{ if .Genres }}
    {{ range $i, $g := .Genres }}
      {{ if or (eq $i 0) (ne .Meta (prmeta $.Genres $i)) }}
        {{ if gt $i 0 }}</div>{{ end }}
        {{ if .Meta }}
        <div class="genre-meta">
          <h2>{{ .Meta }}</h2>
        </div>
        {{ end }}
        <div class="genres-grid">
      {{ end }}
      <a class="genre-tile" href="./g?id={{ $g.ID }}">
        <span class="genre-tile-name">{{ if $g.Desc }}{{ $g.Desc }}{{ else }}{{ $g.Name }}{{ end }}</span>
        {{ if $g.Desc }}<span class="genre-tile-alt">{{ $g.Name }}</span>{{ end }}
        <span class="genre-tile-count">{{ $g.BookCount }}</span>
      </a>
    {{ end }}
    </div>
  {{ end }}
{{ end }}
`

var authorIndexTmpl = `
{{ define "prefix" }}a{{ end }}
{{ define "title"  }}{{ $.I18n.Tr "Авторы" }}{{ end }}
{{ define "main" }}
  {{ range .Authors }}
    <div class="author">
      {{ template "author_monogram" . }}
      <div class="author-name">
        <a class="author-link" href="./a?id={{ .ID }}">
          <span class="first-name">{{ .FirstName }}</span>
          <span class="middle-name">{{ .MiddleName }}</span>
          <span class="last-name">{{ .LastName }}</span>
          {{ if .Nickname }}
            {{ if or .FirstName .MiddleName .LastName }}aka{{ end }} <span class="nickname">{{ .Nickname }}</span>
          {{ end }}
        </a>
      </div>
      {{ template "book_count" args $.I18n . }}
    </div>
  {{ end }}
{{ end }}
`

var sequenceIndexTmpl = `
{{ define "prefix" }}s{{ end }}
{{ define "title" }}{{ $.I18n.Tr "Серии" }}{{ end }}
{{ define "main" }}
  {{ range .Sequences }}
    <div class="sequence">
      <div class="sequence-name">
        <a class="sequence-link" href="./s?id={{ .ID }}">
          <span class="seq-name">{{ .Name }}</span>
        </a>
      </div>
      {{ template "book_count" args $.I18n . }}
    </div>
  {{ end }}
{{ end }}
`

var genreTmpl = `
{{ define "title" }}
  {{ $.I18n.Tr "Жанры" }} / {{ if .Genre.Desc }}{{ .Genre.Desc }}{{ else }}{{ .Genre.Name }}{{ end }}
{{ end }}
{{ define "main" }}
  <div class="books">
    {{ range .Books }}
      {{ template "book_card" args $.I18n . }}
    {{ end }}
  </div>
{{ end }}
`

var authorTmpl = `
{{ define "title" }}
  {{ $.I18n.Tr "Авторы" }} / {{ .Author.FirstName }} {{ .Author.MiddleName }} {{ .Author.LastName }}
{{ end }}
{{ define "main" }}
  <div class="author-books books">
    {{ range .Books }}
      {{ template "book_card" args $.I18n . }}
    {{ end }}
  </div>
  {{ if .Translations }}
    <h2>{{ $.I18n.Tr "Переводы" }}</h2>
    <div class="author-translations books">
      {{ range .Translations }}
        {{ template "book_card" args $.I18n . }}
      {{ end }}
    </div>
  {{ end }}
{{ end }}
`

var sequenceTmpl = `
{{ define "title" }}
  {{ $.I18n.Tr "Серии" }} / {{ .Sequence.Name }}
{{ end }}
{{ define "main" }}
  <div class="books">
    {{ range .Books }}
      {{ template "book_card" args $.I18n . (seqnum .Sequences $.Sequence.ID) }}
    {{ end }}
  </div>
{{ end }}
`

var bookTmpl = `
{{ define "title" }}
  {{ $.I18n.Tr "Книги" }} / {{ .Book.Title }}
{{ end }}
{{ define "styles" }}
  .book-detail {
    display: grid;
    grid-template-columns: minmax(160px, 240px) 1fr;
    gap: var(--space-6);
    align-items: start;
  }
  @media only screen and (max-width: 700px) {
    .book-detail {
      grid-template-columns: 1fr;
    }
    .book-detail-cover .book-cover {
      max-width: 220px;
    }
  }
  .book-detail-cover .book-cover {
    width: 100%;
    border: 1px solid var(--clr-border);
    border-radius: var(--radius-md);
    background-color: var(--clr-bg-alt);
  }
  .buttons {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
    margin-top: var(--space-4);
  }
  .read-button,
  .download-button,
  .download-epub-button,
  .continue-button {
    display: inline-block;
    padding: var(--space-2) var(--space-4);
    border-radius: var(--radius-sm);
    font-size: var(--fs-sm);
    font-weight: var(--fw-medium);
    transition: background-color var(--transition),
                color var(--transition);
  }
  .read-button {
    background-color: var(--clr-accent);
    color: var(--clr-on-accent);
  }
  .read-button:hover {
    background-color: var(--clr-accent-hover);
    color: var(--clr-on-accent);
    text-decoration: none;
  }
  .download-button,
  .download-epub-button,
  .continue-button {
    background-color: transparent;
    border: 1px solid var(--clr-accent);
    color: var(--clr-accent);
  }
  .download-button:hover,
  .download-epub-button:hover,
  .continue-button:hover {
    background-color: var(--clr-accent-soft);
    color: var(--clr-accent);
    text-decoration: none;
  }
  .continue-button[hidden] {
    display: none;
  }
  .annotation {
    margin-top: var(--space-8);
  }
  .annotation-title {
    margin: 0 0 var(--space-3);
    font-size: var(--fs-h2);
  }
  .annotation-empty {
    color: var(--clr-text-muted);
  }
{{ end }}
{{ define "main" }}
  <div class="book-detail">
    <div class="book-detail-cover">
      <img class="book-cover" src="./cover?id={{ .Book.ID }}"
           alt="{{ .Book.Title }}" loading="lazy">
    </div>
    <div class="book-detail-info">
      {{ with .Book }}
        {{ template "book_genres" args $.I18n . }}
        {{ template "book_authors" args $.I18n . }}
        {{ template "book_translators" args $.I18n . }}
        {{ template "book_sequences" args $.I18n . }}
      {{ end }}
      <div class="book-lang">
        <span class="book-lang-text">
          {{- $.I18n.Tr "Язык" -}}:</span>
        {{ if .Language }}
          <a href="#">{{ .Language }}</a>
        {{ else }}
          {{ .Book.Lang }}
        {{ end }}
      </div>
      <div class="buttons">
        <a class="read-button" href="./b?id={{ .Book.ID }}&action=read">
          {{ $.I18n.Tr "Читать" }}</a>
        <a id="continue-reading" class="continue-button" hidden
           href="./b?id={{ .Book.ID }}&action=read"
           data-read="./b?id={{ .Book.ID }}&action=read">
          {{ $.I18n.Tr "Продолжить чтение" }}</a>
        <a class="download-button" href="./b?id={{ .Book.ID }}&action=download">
          {{ $.I18n.Tr "скачать" }} ({{ hrsize .Book.UncompressedSize }})
        </a>
        <a class="download-epub-button" href="./b?id={{ .Book.ID }}&action=download_epub">
          {{ $.I18n.Tr "скачать epub" }}
        </a>
      </div>
    </div>
  </div>
  <div class="annotation">
    <h2 class="annotation-title">{{ $.I18n.Tr "Аннотация" }}</h2>
    {{ if .Ann }}
      {{ .Ann }}
    {{ else }}
      <p class="annotation-empty">{{ $.I18n.Tr "Описание отсутствует" }}</p>
    {{ end }}
  </div>
{{ end }}
`

var bookReadTmpl = `
{{ define "title" }}
  {{ $.I18n.Tr "Книги" }} / {{ .Book.Title }}
{{ end }}
{{ define "styles" }}
  /* Immersive reading: hide the app chrome. */
  .sidebar,
  .main-header {
    display: none;
  }
  .main-wrap {
    padding-bottom: 0;
  }
  main {
    padding: 0;
    max-width: none;
  }
  main > h1 {
    max-width: 42rem;
    margin: var(--space-6) auto var(--space-2);
    padding: 0 var(--space-4);
    font-size: 1.375rem;
    text-align: center;
  }

  /* Reader toolbar. */
  .reader-bar {
    position: sticky;
    top: 0;
    z-index: 40;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
    padding: var(--space-2) var(--space-4);
    background-color: var(--reader-bar-bg, var(--clr-bg-sidebar));
    border-bottom: 1px solid var(--reader-bar-border, var(--clr-border));
  }
  .reader-back {
    display: inline-flex;
    align-items: center;
    gap: var(--space-2);
    min-height: 36px;
    padding: var(--space-1) var(--space-2);
    border-radius: var(--radius-sm);
    font-size: var(--fs-sm);
    font-weight: var(--fw-medium);
    color: var(--reader-text, var(--clr-text));
  }
  .reader-back:hover {
    color: var(--clr-accent);
    text-decoration: none;
  }
  .reader-controls {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-1);
  }
  .reader-controls button {
    min-height: 36px;
    padding: var(--space-1) var(--space-2);
    background-color: transparent;
    border: 1px solid var(--reader-bar-border, var(--clr-border));
    color: var(--reader-text-secondary, var(--clr-text-secondary));
    font-size: var(--fs-sm);
  }
  .reader-controls button:hover {
    background-color: var(--reader-hover, var(--clr-bg-raised));
    color: var(--reader-text, var(--clr-text));
  }
  .reader-controls button.active {
    border-color: var(--clr-accent);
    color: var(--reader-text, var(--clr-text));
  }

  /* Narrow serif reading column. */
  .reader {
    max-width: 42rem;
    margin: 0 auto;
    padding: var(--space-6) var(--space-4) var(--space-10);
    font-family: var(--font-reader);
    font-size: var(--reader-fs, 1.125rem);
    line-height: 1.6;
    color: var(--reader-text, var(--clr-text));
  }

  .title {
    margin-left: 0;
    margin-right: 0;
    font-weight: bold;
  }
  .body > .title {
    font-size: 1.5em;
    margin-top: 0.83em;
    margin-bottom: 0.83em;
  }
  .section > .title {
    font-size: 1.17em;
    margin-top: 1em;
    margin-bottom: 1em;
  }
  .section > .section > .title {
    margin-top: 1.33em;
    margin-bottom: 1.33em;
  }
  .section > .section > .section > .title {
    font-size: .83em;
    margin-top: 1.67em;
    margin-bottom: 1.67em;
  }
  .title {
    font-size: .67em;
    margin-top: 2.33em;
    margin-bottom: 2.33em;
  }
  .text-author {
    text-align: right;
    color: var(--clr-text-muted);
  }
  .subtitle {
    text-align: center;
    font-weight: bold;
  }
  .note {
    vertical-align: super;
  }
  .content p,
  .reader p {
    margin: 0 0 var(--space-3);
  }

  /* Reader themes (this stylesheet only ships with the reading page). */
  html[data-rtheme="light"],
  html[data-rtheme="light"] body {
    background-color: #FAF7F2;
    color: #2B2924;
  }
  html[data-rtheme="light"] .reader-bar {
    --reader-bar-bg: #F3F0E9;
    --reader-bar-border: #E2DDD1;
    --reader-text: #2B2924;
    --reader-text-secondary: #57534A;
    --reader-hover: #FFFFFF;
  }
  html[data-rtheme="light"] .reader {
    --reader-text: #2B2924;
    --clr-text-muted: #57534A;
  }
  html[data-rtheme="light"] .reader a {
    color: #7A5C2E;
  }
  html[data-rtheme="sepia"],
  html[data-rtheme="sepia"] body {
    background-color: #F4ECD8;
    color: #5B4636;
  }
  html[data-rtheme="sepia"] .reader-bar {
    --reader-bar-bg: #EDE3CB;
    --reader-bar-border: #D8CBA8;
    --reader-text: #5B4636;
    --reader-text-secondary: #6E5A45;
    --reader-hover: #F4ECD8;
  }
  html[data-rtheme="sepia"] .reader {
    --reader-text: #5B4636;
    --clr-text-muted: #6E5A45;
  }
  html[data-rtheme="sepia"] .reader a {
    color: #8B5E34;
  }
  html[data-rtheme="dark"],
  html[data-rtheme="dark"] body {
    background-color: #0E1019;
    color: #F5F5FA;
  }
  html[data-rtheme="dark"] .reader-bar {
    --reader-bar-bg: #10111C;
    --reader-bar-border: #303347;
    --reader-text: #F5F5FA;
    --reader-text-secondary: #B4B6C7;
    --reader-hover: #202334;
  }
  html[data-rtheme="dark"] .reader {
    --reader-text: #F5F5FA;
  }
{{ end }}
{{ define "scripts" }}
  const paragraph_count = {{- .ParagraphCount -}};
  const book_title = {{- .Book.Title -}};
  document.addEventListener('DOMContentLoaded', function () {
    var root = document.documentElement;
    var themeButtons = document.querySelectorAll('.rtheme-btn');
    function syncTheme() {
      var current = root.getAttribute('data-rtheme') || 'dark';
      for (var i = 0; i < themeButtons.length; i++) {
        var on = themeButtons[i].getAttribute('data-rtheme') === current;
        themeButtons[i].classList.toggle('active', on);
        themeButtons[i].setAttribute('aria-pressed', on ? 'true' : 'false');
      }
    }
    for (var i = 0; i < themeButtons.length; i++) {
      themeButtons[i].addEventListener('click', function () {
        var t = this.getAttribute('data-rtheme');
        root.setAttribute('data-rtheme', t);
        try {
          localStorage.setItem('fb2index-reader-theme', t);
        } catch (e) {}
        syncTheme();
      });
    }
    syncTheme();

    function getFontSize() {
      var v = parseInt(getComputedStyle(root).getPropertyValue('--reader-fs'), 10);
      return isNaN(v) ? 18 : v;
    }
    function setFontSize(v) {
      v = Math.min(28, Math.max(14, v));
      root.style.setProperty('--reader-fs', v + 'px');
      try {
        localStorage.setItem('fb2index-reader-fs', String(v));
      } catch (e) {}
    }
    var fontDown = document.getElementById('reader-font-down');
    var fontUp = document.getElementById('reader-font-up');
    if (fontDown) {
      fontDown.addEventListener('click', function () { setFontSize(getFontSize() - 1); });
    }
    if (fontUp) {
      fontUp.addEventListener('click', function () { setFontSize(getFontSize() + 1); });
    }
  });
{{ end }}
{{ define "main" }}
  <div class="reader-bar">
    <a class="reader-back" href="./b?id={{ .Book.ID }}">&#8592;&nbsp;{{ $.I18n.Tr "Назад к книге" }}</a>
    <div class="reader-controls">
      <button type="button" class="rtheme-btn" data-rtheme="dark">{{ $.I18n.Tr "Тёмная тема" }}</button>
      <button type="button" class="rtheme-btn" data-rtheme="light">{{ $.I18n.Tr "Светлая тема" }}</button>
      <button type="button" class="rtheme-btn" data-rtheme="sepia">{{ $.I18n.Tr "Сепия" }}</button>
      <button type="button" id="reader-font-down" aria-label="{{ $.I18n.Tr "Уменьшить шрифт" }}" title="{{ $.I18n.Tr "Уменьшить шрифт" }}">A&minus;</button>
      <button type="button" id="reader-font-up" aria-label="{{ $.I18n.Tr "Увеличить шрифт" }}" title="{{ $.I18n.Tr "Увеличить шрифт" }}">A+</button>
    </div>
  </div>
  <div class="reader">
    {{ .HTML }}
  </div>
{{ end }}
`

var searchTmpl = `
{{ define "title" }}{{ $.I18n.Tr "Поиск" }}{{ end }}
{{ define "styles" }}
  .search-form form {
    display: flex;
    gap: var(--space-2);
  }
  .search-form input {
    flex: 1;
  }
  .search-results h2 {
    margin: var(--space-6) 0 var(--space-3);
    font-size: var(--fs-h2);
  }
  .search-no-results {
    color: var(--clr-text-muted);
  }
{{ end }}
{{ define "main" }}
  <div class="search-form">
    <form method="POST" action="./search">
      <div>
        <input type="text" name="query" value="{{ .SearchQuery }}">
        <button type="submit">
          {{ $.I18n.Tr "Искать" }}
        </button>
      </div>
    </form>
  </div>
  {{ if .SearchQuery }}
    <div class="search-results">
      {{ if not (or .Authors .Sequences .Books) }}
        <p class="search-no-results">{{ $.I18n.Tr "Ничего не найдено." }}</p>
      {{ end }}
      {{ if .Authors }}
        <h2>{{ $.I18n.Tr "Найденные авторы" }}</h2>
        <div class="search-results-authors">
          {{ range .Authors }}
            <div class="author">
              {{ template "author_monogram" . }}
              <a class="author-link" href="./a?id={{ .ID }}">
                {{ .FirstName }} {{ .MiddleName }} {{ .LastName }}{{ if .Nickname }}{{ if or .FirstName .LastName }} (aka {{ .Nickname }}){{ else }}{{ .Nickname }}{{ end }}{{ end }}</a>
            </div>
          {{ end }}
        </div>
      {{ end }}
      {{ if .Sequences }}
        <h2>{{ $.I18n.Tr "Найденные серии" }}</h2>
        <div class="search-results-sequences">
          {{ range .Sequences }}
            <div class="sequence">
              <a class="sequence-link" href="./s?id={{ .ID }}">{{ .Name }}</a>
            </div>
          {{ end }}
        </div>
      {{ end }}
      {{ if .Books }}
        <h2>{{ $.I18n.Tr "Найденные книги" }}</h2>
        <div class="search-results-books books">
          {{ range .Books }}
            {{ template "book_card" args $.I18n . }}
          {{ end }}
        </div>
      {{ end }}
    </div>
  {{ end }}
{{ end }}
`
