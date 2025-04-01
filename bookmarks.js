let bmvisible = false;
function getBookmarks() {
    return JSON.parse(localStorage.getItem('bookmarks') || '[]');
}

function setBookmarks(bookmarks) {
    localStorage.setItem('bookmarks', JSON.stringify(bookmarks));
    updateBookmarks();
}

function updateBookmarks() {
    const content = document.getElementById('bookmarks_content');
    const bookmarks = getBookmarks();
    content.innerHTML = '';
    bookmarks.forEach(
        (b) =>
            (content.innerHTML +=
                '<span><a href="' +
                b.href +
                '">' +
                b.title +
                '</a> (' +
                (b.perc || 0) +
                '%) | <a style="font-weight: bold;" href="#" onClick="delBookmark(\'' +
                b.href +
                '\')">{{- $.I18n.Tr "Удалить" -}}</a></span>')
    );
}

function toggleBookmarks() {
    bmvisible = !bmvisible;
    document.getElementById('bookmarks').style.display = bmvisible
        ? 'block'
        : 'none';
    updateBookmarks();
}

function delBookmark(href) {
    if (!confirm('{{- $.I18n.Tr "Удалить закладку?" -}}')) {
        return;
    }
    const bookmarks = getBookmarks();
    setBookmarks(bookmarks.filter((b) => b.href !== href));
}

function addBookmark() {
    setTimeout(() => {
        const bookmarks = getBookmarks();
        let updated = false;
        const href_base = location.pathname + location.search;
        const last_section = document.querySelector('div.section:last-child');
        let last_id = 0;
        for (let i = last_section.childNodes.length - 1; i >= 0; i--) {
            const item = last_section.childNodes.item(i);
            if (item.id && item.id.startsWith('p-')) {
                last_id = parseInt(item.id.slice(2));
                break;
            }
        }
        const hash = location.hash;
        const pos = hash.startsWith('#p-') ? parseInt(hash.slice(3)) : 0;
        const perc = !last_id || !pos ? 0 : Math.round((pos * 100) / last_id);
        bookmarks.forEach((b) => {
            const u = new URL(b.href, location.href);
            const b_base = u.pathname + u.search;
            if (b_base === href_base) {
                b.href = href_base + hash;
                b.perc = perc;
                updated = true;
            }
        });
        if (!updated) {
            const title = document
                .querySelector('body > header > h1')
                .innerText.replace(/[^/]*\//, '');
            bookmarks.push({ title, href: href_base + hash, perc });
        }
        setBookmarks(bookmarks);
    }, 0);
}
