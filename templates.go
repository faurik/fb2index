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
		if name == "book_index" || name == "author_index" || name == "sequence_index" {
			templates[name] = mustParse(source, pager, base)
		} else {
			templates[name] = mustParse(source, base)
		}
	}
}

//go:embed bookmarks.js
var bookmarksjs string

var base = `
{{ define "base" }}
<!DOCTYPE html>
<html>
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>{{ template "title" . }}</title>
  <style>
    body {
      margin: 40px auto;
      max-width: 650px;
      line-height: 1.6;
      font-size: 18px;
      color: #444;
      padding: 0 10px;
      word-wrap: break-word;
    }
    h1, h2, h3 {
      line-height: 1.2;
    }
    .book {
      margin-bottom: 10px;
    }
    .book:nth-child(even) {
      background-color: #ddd;
    }
    .book-lang,
    .book-genres,
    .book-authors,
    .book-translators,
    .book-sequences {
      font-size: small;
      color: #aaa;
    }
    .book-genre:not(:last-child):after,
    .book-author:not(:last-child):after,
    .book-translator:not(:last-child):after,
    .book-sequence:not(:last-child):after {
      content: ",";
    }
    .text-pages {
      color: #aaa;
    }
    .num-books {
      font-size: small;
      color: #aaa;
    }
    .author:nth-child(even) {
      background-color: #ddd;
    }
    .sequence:nth-child(even) {
      background-color: #ddd;
    }
    .genre {
      margin-left: 20px;
    }
    .parlink {
      display: none;
      text-decoration: none;
      color: black;
    }
    @media only screen and (max-width: 600px) {
      p:hover .parlink-end {
        position: relative;
        display: inline;
        left: 10px;
      }
    }
    @media only screen and (min-width: 600px) {
      p {
        padding-left: 60px;
      }
      .parlink {
        position: absolute;
        transform: translateX(-40px);
      }
      p:hover .parlink-start {
        display: inline;
      }
    }
    .bookmarks {
      display: flex;
      flex-direction: column;
      gap: 1;
    }
    .scroll-btn {
      position: fixed;
      right: 10px;
      bottom: 10px;
      width: 40px;
      height: 40px;
      border-radius: 10px;
      border: 1px solid gray;
      text-align: center;
      align-content: center;
      background-color: black;
      opacity: 0.3;
      text-decoration: none;
      transition: 0.3s ease-out;
      display: block;
    }
    {{ template "styles" }}
  </style>
  <link rel="stylesheet" type="text/css" href="./external.css">
  <script>
    {{ template "scripts" . }}
    ` + bookmarksjs + `
  </script>
</head>
<body>
  <header>
    <nav>
      <a class="top-nav-link" href="./b">
        {{- $.I18n.Tr "Книги" -}}
      </a>
      <a class="top-nav-link" href="./g">
        {{- $.I18n.Tr "Жанры" -}}
      </a>
      <a class="top-nav-link" href="./a">
        {{- $.I18n.Tr "Авторы" -}}
      </a>
      <a class="top-nav-link" href="./s">
        {{- $.I18n.Tr "Серии" -}}
      </a>
      <a class="top-nav-link" href="./search">
        {{- $.I18n.Tr "Поиск" -}}
      </a>
      <a class="top-nav-link" onclick="toggleBookmarks(event)" href="#">
        {{- $.I18n.Tr "Закладки" -}}
      </a>
    </nav>
    <div id="bookmarks" style="display: none;">
      <h2>{{- $.I18n.Tr "Список закладок" -}}</h2>
      <div id="bookmarks_content" class="bookmarks"></div>
    </div>
    <h1>{{ template "title" . }}</h1>
  </header>
  <nav>
    {{ template "pager" . }}
  </nav>
  <main>
    {{ template "main" . }}
  </main>
  <nav>
    {{ template "pager" . }}
  </nav>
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
    {{ if gt $PrevPage 1 }}
      <a class="first-page-link" href="./{{ template "prefix" }}">{{ if gt (dec $PrevPage) 1 }}{{ $.I18n.Tr "Первая" }}{{ else }}1{{ end }}</a>
    {{ end }}
    {{ if gt (dec $PrevPage) 1 }}...{{ end }}
    {{ if ge $PrevPage 1 }}
      <a class="prev-page-link" href="./{{ template "prefix" }}?page={{ $PrevPage }}">{{ $PrevPage }}</a>
    {{ end }}
    <span class="current-page-number">{{ .PageNumber }}</span>
    {{ if le $NextPage .TotalPages }}
      <a class="next-page-link" href="./{{ template "prefix" }}?page={{ $NextPage }}">{{ $NextPage }}</a>
    {{ end }}
    {{ if lt (inc $NextPage) .TotalPages }}...{{ end }}
    {{ if lt $NextPage .TotalPages }}
    <a class="last-page-link" href="./{{ template "prefix" }}?page={{ .TotalPages }}">{{ if lt (inc $NextPage) .TotalPages }}{{ $.I18n.Tr "Последняя" }}{{ else }}{{ .TotalPages }}{{ end }}</a>
    {{ end }}
  {{ end }}
{{ end }}
{{ define "prefix" }}{{ end }}
`

var bookIndexTmpl = `
{{ define "prefix" }}b{{ end }}
{{ define "title" }}{{ $.I18n.Tr "Книги" }}{{ end }}
{{ define "main" }}
  {{ range .Books }}
    <div class="book">
      <div class="book-title">
        <a class="book-link" href="./b?id={{ .ID }}">{{ .Title }}</a>
      </div>
      {{ template "book_genres" args $.I18n . }}
      {{ template "book_authors" args $.I18n . }}
      {{ template "book_translators" args $.I18n . }}
      {{ template "book_sequences" args $.I18n . }}
    </div>
  {{ end }}
{{ end }}
`

var genreIndexTmpl = `
{{ define "title" }}{{ $.I18n.Tr "Жанры" }}{{ end }}
{{ define "main" }}
  {{ range $i, $g := .Genres }}
    {{ if ne .Meta (prmeta $.Genres $i) }}
      <div class="genre-meta">
        <h2>{{ .Meta }}</h2>
      </div>
    {{ end }}
    <div class="genre">
      <div class="genre-name">
        <a class="genre-link" href="./g?id={{ .ID }}">
          <span class="genre-desc">{{ if .Desc }}{{ .Desc }}{{ else }}{{ .Name }}{{ end }}</span></a>
        {{ if .Desc }}(<span class="genre-name">{{ .Name }}</span>){{ end }}
      </div>
      {{ template "book_count" args $.I18n . }}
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
  {{ range .Books }}
    <div class="book">
      <div class="book-title">
        <a class="book-link" href="./b?id={{ .ID }}">{{ .Title }}</a>
      </div>
      {{ if gt (len .Genres) 1 }}
        <div class="book-genres">
          <span class="text-genres">{{ $.I18n.TrPluralize "Жанр" (dec (len .Genres)) }}:</span>
            {{ range .Genres }}
              {{ if ne .ID $.Genre.ID }}
                <span class="book-genre">
                  <a class="genre-link" href="./g?id={{ .ID }}">
                    {{ if .Desc }}{{ .Desc }}{{ else }}{{ .Name }}{{ end }}</a>
                </span>
              {{ end }}
            {{ end }}
        </div>
      {{ end }}
      {{ template "book_authors" args $.I18n . }}
      {{ template "book_translators" args $.I18n . }}
      {{ template "book_sequences" args $.I18n . }}
    </div>
  {{ end }}
{{ end }}
`

var authorTmpl = `
{{ define "title" }}
  {{ $.I18n.Tr "Авторы" }} / {{ .Author.FirstName }} {{ .Author.MiddleName }} {{ .Author.LastName }}
{{ end }}
{{ define "main" }}
  <div class="author-books">
    {{ range .Books }}
      <div class="book">
        <div class="book-title">
          <a class="book-link" href="./b?id={{ .ID }}">{{ .Title }}</a>
        </div>
        {{ template "book_genres" args $.I18n . }}
        {{ if gt (len .Authors) 1 }}
          <div class="book-authors">
              <span class="text-authors">{{ $.I18n.TrPluralize "Соавтор" (dec (len .Authors)) }}:</span>
              {{ range .Authors }}
                {{ if ne .ID $.Author.ID }}
                  <span class="book-author">
                    <a class="author-link" href="./a?id={{ .ID }}">
                      {{ .FirstName }} {{ .MiddleName }} {{ .LastName }}{{ if .Nickname }}{{ if or .FirstName .LastName }} (aka {{ .Nickname }}){{ else }}{{ .Nickname }}{{ end }}{{ end }}</a>
                  </span>
                {{ end }}
              {{ end }}
          </div>
        {{ end }}
        {{ template "book_translators" args $.I18n . }}
        {{ template "book_sequences" args $.I18n . }}
      </div>
    {{ end }}
  </div>
  {{ if .Translations }}
    <h2>{{ $.I18n.Tr "Переводы" }}</h2>
    <div class="author-translations">
      {{ range .Translations }}
        <div class="book">
          <div class="book-title">
            <a class="book-link" href="./b?id={{ .ID }}">{{ .Title }}</a>
          </div>
          {{ template "book_genres" args $.I18n . }}
          {{ template "book_authors" args $.I18n . }}
          {{ if gt (len .Translators) 1 }}
            <div class="book-translators">
              <span class="text-translators">{{ $.I18n.TrPluralize "Сопереводчик" (dec (len .Translators)) }}:</span>
                {{ range .Translators }}
                  {{ if ne .ID $.Author.ID }}
                    <span class="book-translator">
                      <a class="author-link" href="./a?id={{ .ID }}">
                        {{ .FirstName }} {{ .MiddleName }} {{ .LastName }}{{ if .Nickname }}{{ if or .FirstName .LastName }} (aka {{ .Nickname }}){{ else }}{{ .Nickname }}{{ end }}{{ end }}</a>
                    </span>
                  {{ end }}
                {{ end }}
            </div>
          {{ end }}
          {{ template "book_sequences" args $.I18n . }}
        </div>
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
  {{ range .Books }}
    <div class="book">
      <div class="book-title">
        <span class="number-in-sequence">
          {{ with $n := (index .Sequences 0).Number }}
            {{ if $n }}{{ $n }}.{{ end }} -
          {{ end }}
        </span>
        <a class="book-link" href="./b?id={{ .ID }}">{{ .Title }}</a>
      </div>
      {{ template "book_genres" args $.I18n . }}
      {{ template "book_authors" args $.I18n . }}
      {{ template "book_translators" args $.I18n . }}
      {{ if gt (len .Sequences) 1 }}
        <div class="book-sequences">
          <span class="text-series">{{ $.I18n.TrPluralize "Серия" (dec (len .Sequences)) }}:</span>
            {{ range .Sequences }}
              {{ if ne .ID ($.Sequence.ID) }}
                <span class="book-sequence">
                  <a class="sequence-link" href="./s?id={{ .ID }}">{{ .Name }}</a>{{ if .Number }}-{{ .Number }}{{ end }}
                </span>
              {{ end }}
            {{ end }}
        </div>
      {{ end }}
    </div>
  {{ end }}
{{ end }}
`

var bookTmpl = `
{{ define "title" }}
  {{ $.I18n.Tr "Книги" }} / {{ .Book.Title }}
{{ end }}
{{ define "styles" }}
  .buttons {
    float: right;
  }
  .annotation > img {
    max-width: 250px;
    max-height: 300px;
    float: left;
    margin: 10px;
  }
{{ end }}
{{ define "main" }}
  <div class="book-lang">
    <span class="book-lang-text">
      {{- $.I18n.Tr "Язык" -}}:</span>
    {{ if .Language }}
      <a href="#">{{ .Language }}</a>
    {{ else }}
      {{ .Book.Lang }}
    {{ end }}
  </div>
  {{ with .Book }}
    {{ template "book_genres" args $.I18n . }}
    {{ template "book_authors" args $.I18n . }}
    {{ template "book_translators" args $.I18n . }}
    {{ template "book_sequences" args $.I18n . }}
  {{ end }}
  <div class="buttons">
    <a class="read-button" href="./b?id={{ .Book.ID }}&action=read">
      ({{ $.I18n.Tr "читать" }})</a>
    <a class="download-button" href="./b?id={{ .Book.ID }}&action=download">
      ({{ $.I18n.Tr "скачать" }} ({{ hrsize .Book.UncompressedSize }}))
    </a>
  </div>
  <div class="annotation">
    <img class="book-cover" src="./i/{{ if .Cover }}{{ .Cover }}{{ else }}no-cover.png{{ end }}">
    {{ .Ann }}
  </div>
{{ end }}
`

var bookReadTmpl = `
{{ define "title" }}
  {{ $.I18n.Tr "Книги" }} / {{ .Book.Title }}
{{ end }}
{{ define "styles" }}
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
  }
  .subtitle {
    text-align: center;
    font-weight: bold;
  }
  .note {
    vertical-align: super;
  }
  .book-link {
    font-size: small;
  }
  .back {
    display: block;
    transform: scale(1.3) rotate(-90deg) translate(-25px, 50px);
    transform-origin: left;
    text-decoration: none;
    width: 25px;
  }
{{ end }}
{{ define "scripts" }}
  const paragraph_count = {{- .ParagraphCount -}};
  const book_title = {{- .Book.Title -}};
{{ end }}
{{ define "main" }}
  <div>
    <a class="book-link" href="./b?id={{ .Book.ID }}">
      {{- $.I18n.Tr "Страница книги" -}}
    </a>
  </div>
  <div class="content">
    {{ .HTML }}
  </div>
{{ end }}
`

var searchTmpl = `
{{ define "title" }}{{ $.I18n.Tr "Поиск" }}{{ end }}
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
        {{ $.I18n.Tr "Ничего не найдено." }}
      {{ end }}
      {{ if .Authors }}
        <h2>{{ $.I18n.Tr "Найденные авторы" }}</h2>
        <div class="search-results-authors">
          {{ range .Authors }}
            <div class="author">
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
        <div class="search-results-books">
          {{ range .Books }}
            <div class="book">
              <div class="book-title">
                <a class="book-link" href="./b?id={{ .ID }}">{{ .Title }}</a>
              </div>
              {{ template "book_genres" args $.I18n . }}
              {{ template "book_authors" args $.I18n . }}
              {{ template "book_translators" args $.I18n . }}
              {{ template "book_sequences" args $.I18n . }}
            </div>
          {{ end }}
        </div>
      {{ end }}
    </div>
  {{ end }}
{{ end }}
`
