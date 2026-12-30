# UI Audit — templates.go (step 1 of redesign)

Scope: everything the new design must keep working. Source: `templates.go`
(inline CSS in `base`, page templates, `styles`/`scripts`/`pager` overrides),
`bookmarks.js` (embedded), `dark.css` (optional external override via `-css`).

## 1. Base layout & shell (template `base`)

- `<header>` → top `<nav>` with 6 links: `a.top-nav-link` — Книги `./b`,
  Жанры `./g`, Авторы `./a`, Серии `./s`, Поиск `./search`,
  Закладки `href="#" onclick="toggleBookmarks(event)"`.
- Bookmarks panel: `div#bookmarks` (inline `display:none`) → `h2` +
  `div#bookmarks_content.bookmarks` (filled by bookmarks.js).
- `h1` page title via template `title`.
- Two `<nav>` blocks wrapping `{{ template "pager" }}` above and below `<main>`.
- `<head>` hooks: inline `<style>` (all current CSS), `styles` template
  override slot, `scripts` template override slot, embedded `bookmarksjs`,
  `link rel=stylesheet href="./external.css"` (served by `-css` flag, else 404).
- Viewport meta already present (mobile-ready).

## 2. Existing inline CSS (all in `base`, to be replaced/reworked)

- `body`: centered 650px column, 40px margins, 18px/1.6, color #444.
- Zebra striping: `.book:nth-child(even)`, `.author:nth-child(even)`,
  `.sequence:nth-child(even)` → `#ddd`.
- Meta rows: `.book-lang`, `.book-genres`, `.book-authors`,
  `.book-translators`, `.book-sequences` (small, #aaa).
- Comma separators via `:not(:last-child):after` on `.book-genre`,
  `.book-author`, `.book-translator`, `.book-sequence`.
- `.text-pages`, `.num-books` (#aaa small).
- `.genre` (margin-left 20px), `.parlink` hover-reveal links
  (`.parlink-start`/`.parlink-end`, media queries at 600px) — reader
  paragraph bookmarking affordance; the anchors themselves are generated
  server-side in `xml.go` (`<a class="parlink parlink-start|parlink-end"
  href="#p-N" onclick="addBookmark()">¶</a>`).
- `.bookmarks` flex column; `.scroll-btn` fixed bottom-right 40×40 button
  (created by bookmarks.js, `className = 'scroll-btn'`).
- `dark.css` overrides under `prefers-color-scheme: dark` for: body,
  zebra rows, `a`, `.parlink`, `a:visited`, `input`, `img`.

## 3. Shared partials (book cards / counts)

- `book_genres`, `book_authors`, `book_translators`, `book_sequences`:
  wrappers `.book-genres/.book-authors/.book-translators/.book-sequences`,
  label spans `.text-genres/.text-authors/.text-translators/.text-series`
  (i18n pluralized), items `.book-genre/.book-author/.book-translator/
  .book-sequence` with links `.genre-link → ./g?id=`, `.author-link →
  ./a?id=`, `.sequence-link → ./s?id=`.
- `book_count`: `.num-books` > `.text-num-books` + `.book-count`.
- `pager`: shown only if >1 page; `.text-pages` label; links
  `.first-page-link`, `.prev-page-link`, `.current-page-number` (span),
  `.next-page-link`, `.last-page-link`; URL prefix per page via `prefix`
  template (`b`/`a`/`s` only; genre has none).

## 4. Page templates & their elements

- `book_index` (`./b`): `.book` > `.book-title` > `a.book-link` (`./b?id=`)
  + 4 meta partials. Paged.
- `genre_index` (`./g`, unpaged): `.genre-meta h2` section headers (grouped
  by `.Meta`), `.genre` > `.genre-name` > `a.genre-link` with `.genre-desc`
  (+ optional real `.genre-name` in parens), `book_count`.
- `author_index` (`./a`): `.author` > `.author-name` > `a.author-link` with
  spans `.first-name/.middle-name/.last-name/.nickname` + "aka";
  `book_count`. Paged.
- `sequence_index` (`./s`): `.sequence` > `.sequence-name` >
  `a.sequence-link` > `.seq-name`; `book_count`. Paged.
- `genre` (`./g?id=`): book list; "other genres" block excluding current;
  same book partials.
- `author` (`./a?id=`): `.author-books` list (co-authors block when >1),
  `h2` "Переводы" + `.author-translations` list (co-translators block).
- `sequence` (`./s?id=`): `.number-in-sequence` prefix (N.) per book;
  "other sequences" block excluding current.
- `book` (`./b?id=`): `styles` override adds `.buttons {float:right}`,
  `.annotation > img` float; elements: `.book-lang` + `.book-lang-text`,
  meta partials, `.buttons` with `a.read-button` (`&action=read`),
  `a.download-button` (`&action=download`, shows `hrsize`),
  `a.download-epub-button` (`&action=download_epub`); `.annotation` with
  `img.book-cover` (`./i/<cover>` or `./i/no-cover.png`) + annotation HTML.
- `book_read` (`./b?id=...&action=read`): `styles` override defines
  `.title` heading sizes (nested `.section > .title`, `.body > .title`),
  `.text-author`, `.subtitle`, `.note` (super), `.book-link`, `.back`;
  `scripts` override emits `paragraph_count` and `book_title` JS consts;
  main = book-page link + `.content` div with raw converted HTML
  (bookmarks.js inserts `.parlink` anchors into paragraphs).
- `search` (`./search`, GET/POST): `.search-form` > `form method=POST
  action=./search` with `input[name=query]` (value = `SearchQuery`) +
  submit button; results: `.search-results` with "nothing found" message,
  `h2` sections + `.search-results-authors` (`.author` > `.author-link`),
  `.search-results-sequences` (`.sequence` > `.sequence-link`),
  `.search-results-books` (`.book` cards with all 4 partials).

## 5. Interactions & functional contracts to preserve

1. Top-nav links + bookmarks toggle (`toggleBookmarks`, ids
   `bookmarks`, `bookmarks_content`) — driven by bookmarks.js.
2. Reader bookmarking: `paragraph_count`/`book_title` consts,
   server-generated `.parlink-start/.parlink-end` anchors
   (`onclick="addBookmark()"` defined in bookmarks.js) with the hover-reveal
   CSS, `.scroll-btn` created by bookmarks.js (up/down buttons appear after
   1000px scroll).
3. Pagination links with `?page=N` and per-section prefixes (`b`, `a`, `s`).
4. Search: POST form field name `query`, GET shows empty form.
5. Book actions: read / download / download_epub via `action` query param;
   cover images via `/i/<id>_<sum>` and fallback `/i/no-cover.png`.
6. All internal links use relative `./x?id=N` form (server at any path).
7. i18n: every user-facing string goes through `$.I18n.Tr`/`TrPluralize` —
   no hardcoded text may be added/removed.
8. `-css` external stylesheet override must keep working (`external.css`).
9. Templates parsed via `mustParse(page, pager, base)` for the three paged
   indexes, `(page, base)` otherwise; `styles`/`scripts` are per-page
   override slots executed inside `base`.