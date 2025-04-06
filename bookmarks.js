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

let pos = 0;

function create_scroll_btn(html, onclick) {
    const button = document.createElement('a');
    button.innerHTML = html;
    button.className = 'scroll-btn';
    button.href = '#';
    button.onclick = (e) => {
        e.preventDefault();
        onclick();
    };
    return button;
}

window.onload = () => {
    const down = create_scroll_btn('&#128317', () => {
        window.scrollTo({ top: pos });
    });
    const up = create_scroll_btn('&#128316', () => {
        if (window.scrollY < 1000) {
            return;
        }
        pos = window.scrollY;
        up.style.bottom = '60px';
        window.scrollTo({ top: 0 });
        down.style.visibility = '';
        down.style.opacity = '';
    });
    document.body.appendChild(up);
    document.body.appendChild(down);
    down.style.opacity = 0;
    down.style.visibility = 'hidden';
    window.onscroll = () => {
        if (window.scrollY > 1000) {
            if (down.style.visibility === '') {
                down.style.opacity = 0;
                down.style.visibility = 'hidden';
                up.style.bottom = '10px';
            }
        } else {
            if (pos && down.style.visibility !== '') {
                up.style.bottom = '60px';
                down.style.visibility = '';
                down.style.opacity = '';
            }
        }
    };
};
