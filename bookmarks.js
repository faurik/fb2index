// Storage format (kept stable across redesigns):
// localStorage key "bookmarks" holds a JSON array of
// { title: string, href: string, perc: number } entries.
function getBookmarks() {
    return JSON.parse(localStorage.getItem('bookmarks') || '[]');
}

function setBookmarks(bookmarks) {
    localStorage.setItem('bookmarks', JSON.stringify(bookmarks));
    updateBookmarks();
}

function bookmarksDrawer() {
    return document.getElementById('bookmarks');
}

function updateBookmarks(e) {
    const content = document.getElementById('bookmarks_content');
    const bookmarks = getBookmarks();
    content.innerHTML = '';
    if (!bookmarks.length) {
        const empty = document.createElement('p');
        empty.className = 'bm-empty';
        empty.textContent = '{{- $.I18n.Tr "Закладок пока нет" -}}';
        content.appendChild(empty);
        return;
    }
    bookmarks.forEach(
      (b) => {
        const perc = b.perc || 0;
        const item = document.createElement('div');
        item.className = 'bm-item';

        const info = document.createElement('div');
        info.className = 'bm-item-info';

        const link = document.createElement('a');
        link.className = 'bm-item-title';
        link.href = encodeURI(b.href);
        link.textContent = b.title;

        const progress = document.createElement('div');
        progress.className = 'bm-progress';
        const fill = document.createElement('div');
        fill.className = 'bm-progress-fill';
        fill.style.width = perc + '%';
        progress.appendChild(fill);

        const label = document.createElement('span');
        label.className = 'bm-progress-label';
        label.textContent = perc + '%';

        info.appendChild(link);
        info.appendChild(progress);

        const del = document.createElement('button');
        del.type = 'button';
        del.className = 'bm-delete';
        del.title = '{{- $.I18n.Tr "Удалить" -}}';
        del.setAttribute('aria-label', '{{- $.I18n.Tr "Удалить" -}}');
        del.addEventListener('click', () => {
            delBookmark(b.href);
        });

        item.appendChild(info);
        item.appendChild(label);
        item.appendChild(del);
        content.appendChild(item);
      });
}

function positionBookmarksPanel() {
    const drawer = bookmarksDrawer();
    if (!drawer) {
        return;
    }
    const panel = drawer.querySelector('.bm-panel');
    if (!panel) {
        return;
    }
    const nav = document.getElementById('bookmarks-nav');
    const rect = nav ? nav.getBoundingClientRect() : null;
    const margin = 16;
    const navVisible =
        rect !== null &&
        rect.width > 0 &&
        rect.height > 0 &&
        rect.left >= 0 &&
        rect.top >= 0 &&
        rect.left < window.innerWidth &&
        rect.top < window.innerHeight;
    if (navVisible) {
        // Beside the sidebar, aligned with the top of the nav item.
        const top = Math.min(
            Math.max(rect.top, margin),
            window.innerHeight - margin - 48
        );
        const left = Math.min(
            rect.right + margin,
            window.innerWidth - margin - 120
        );
        panel.style.top = Math.max(top, margin) + 'px';
        panel.style.left = Math.max(left, margin) + 'px';
        panel.style.right = 'auto';
    } else {
        // Fallback: top-right corner (e.g. reader page without sidebar).
        panel.style.top = margin + 'px';
        panel.style.left = 'auto';
        panel.style.right = margin + 'px';
    }
}

function clampBookmarksPanel() {
    const drawer = bookmarksDrawer();
    if (!drawer || !drawer.classList.contains('open')) {
        return;
    }
    const panel = drawer.querySelector('.bm-panel');
    if (!panel) {
        return;
    }
    const margin = 16;
    const rect = panel.getBoundingClientRect();
    if (rect.top < margin) {
        panel.style.top = margin + 'px';
    }
    if (rect.bottom > window.innerHeight - margin) {
        const top = Math.max(margin, window.innerHeight - margin - rect.height);
        panel.style.top = top + 'px';
    }
    if (rect.right > window.innerWidth - margin) {
        panel.style.left = 'auto';
        panel.style.right = margin + 'px';
    } else if (rect.left < margin) {
        panel.style.left = margin + 'px';
    }
}

function onBookmarksViewportChange() {
    const drawer = bookmarksDrawer();
    if (drawer && drawer.classList.contains('open')) {
        positionBookmarksPanel();
    }
}

function bindBookmarksViewport() {
    window.addEventListener('resize', onBookmarksViewportChange);
    window.addEventListener('scroll', onBookmarksViewportChange, {
        passive: true,
    });
}

function unbindBookmarksViewport() {
    window.removeEventListener('resize', onBookmarksViewportChange);
    window.removeEventListener('scroll', onBookmarksViewportChange);
}

function toggleBookmarks(e) {
    e.preventDefault();
    const drawer = bookmarksDrawer();
    if (!drawer) {
        return;
    }
    const open = drawer.classList.toggle('open');
    drawer.setAttribute('aria-hidden', open ? 'false' : 'true');
    if (open) {
        updateBookmarks();
        positionBookmarksPanel();
        requestAnimationFrame(clampBookmarksPanel);
        bindBookmarksViewport();
    } else {
        unbindBookmarksViewport();
    }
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
        const hash = location.hash;
        const pos = hash.startsWith('#p-') ? parseInt(hash.slice(3)) : 0;
        const perc =
            !paragraph_count || !pos
                ? 0
                : Math.round((pos * 100) / paragraph_count);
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
            bookmarks.push({ title: book_title, href: href_base + hash, perc });
        }
        setBookmarks(bookmarks);
    }, 0);
}

function initContinueReading() {
    const el = document.getElementById('continue-reading');
    if (!el) {
        return;
    }
    let bookmarks;
    try {
        bookmarks = getBookmarks();
    } catch (e) {
        return;
    }
    const readURL = new URL(el.dataset.read, location.href);
    const readBase = readURL.pathname + readURL.search;
    let best = null;
    bookmarks.forEach((b) => {
        if (!b || !b.href) {
            return;
        }
        let u;
        try {
            u = new URL(b.href, location.href);
        } catch (e) {
            return;
        }
        if (u.pathname + u.search !== readBase) {
            return;
        }
        if (!best || (b.perc || 0) > (best.perc || 0)) {
            best = b;
        }
    });
    if (best) {
        el.href = encodeURI(best.href);
        el.hidden = false;
    }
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
    // Close the bookmarks drawer and the nav drawer with Escape.
    document.addEventListener('keydown', (e) => {
        if (e.key !== 'Escape') {
            return;
        }
        const drawer = bookmarksDrawer();
        if (drawer && drawer.classList.contains('open')) {
            toggleBookmarks(e);
        }
        document.body.classList.remove('nav-open');
    });

    initContinueReading();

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