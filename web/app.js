'use strict';

const $ = (id) => document.getElementById(id);
const CLEAR_DELAY = 1500;

let state = { folders: [], current: 1, sets: [] };
let card = null;
let view = 'main'; // main | folders | list
let listReturn = 'main';

let code = '';
let codeTimer = null;
let entry = null; // { found: Promise<card|null> } for the code being typed

let searching = false;
let results = [];
let resultIndex = 0;
let searchSeq = 0;
let pendingSearch = Promise.resolve();

let folderIndex = 0;
let deleteArmed = 0;
let editing = null; // 'new' | 'rename'

let queue = Promise.resolve();
function enqueue(fn) {
  queue = queue.then(fn).catch((err) => showError(err.message));
  return queue;
}

async function api(path, body) {
  const opts = body === undefined ? {} : {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  };
  const res = await fetch(path, opts);
  const data = await res.json();
  if (!res.ok) {
    const err = new Error(data.error || res.statusText);
    err.status = res.status;
    throw err;
  }
  return data;
}

const money = (n) => '$' + n.toFixed(2);
const unitPrice = (c) => c.price || c.foilPrice || 0;
const plural = (n) => `${n} card${n === 1 ? '' : 's'}`;
const currentFolder = () => state.folders.find((f) => f.id === state.current) || state.folders[0];

function showError(msg) {
  const el = $(view === 'folders' ? 'folderMsg' : 'entryError');
  el.classList.remove('ok');
  el.textContent = msg;
}

function setState(next) {
  const changed = state.updated !== next.updated;
  const foldersChanged = JSON.stringify(state.folders) !== JSON.stringify(next.folders) || state.current !== next.current;
  state = next;
  const master = state.folders.find((f) => f.id === 1);
  const cur = currentFolder();
  $('masterTotal').textContent = `Master Bulk: ${plural(master ? master.count : 0)}`;
  $('currentName').textContent = cur.name;
  $('currentCount').textContent = `${plural(cur.count)} in this folder`;

  const sets = $('sets');
  sets.replaceChildren(...state.sets.map((s) => {
    const el = document.createElement('span');
    const b = document.createElement('b');
    b.textContent = s.number;
    el.append(b, ` ${s.name}`);
    return el;
  }));
  renderStatus();
  renderHint();
  if (view === 'folders' && foldersChanged) renderFolders();
  return changed;
}

function renderStatus() {
  const el = $('status');
  if (state.refreshing) {
    el.textContent = 'Updating card data from riftbound.gg...';
  } else if (state.refreshErr) {
    el.textContent = state.updated
      ? `Could not update riftbound.gg data. Using prices from ${when(state.updated)}.`
      : 'Could not reach riftbound.gg. Using the bundled card data.';
  } else if (state.updated) {
    el.textContent = `Prices from riftbound.gg, updated ${when(state.updated)}. Refreshes hourly.`;
  } else {
    el.textContent = 'Using bundled card data.';
  }
}

function when(ts) {
  const d = new Date(ts * 1000);
  const time = d.toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' });
  return d.toDateString() === new Date().toDateString() ? time : `${d.toLocaleDateString()} ${time}`;
}

function renderHint() {
  if (searching) {
    $('hint').textContent = 'Shows cards you own first. Up / Down to choose, Esc to finish.';
    return;
  }
  const last = state.sets.length ? state.sets[state.sets.length - 1].number : 5;
  $('hint').textContent = `Number (3-4 chars) + set 1-${last}. Clears 1.5s after typing stops, or on . / Backspace.`;
}

function renderKeys() {
  const items = searching
    ? [['Enter: add 1', 'add'], ['Delete: remove 1', 'remove'], ['Up / Down: choose'], ['Esc: done', 'search']]
    : [['Enter: add 1', 'add'], ['Delete: remove 1', 'remove'], ['F: folders', 'folders'], ['L: view list', 'list'], ['/: find by name', 'search']];
  $('mainKeys').replaceChildren(...items.map(([label, action]) => {
    const el = document.createElement(action ? 'button' : 'span');
    el.textContent = label;
    if (action) {
      el.className = 'link';
      el.dataset.action = action;
    }
    return el;
  }));
}

function renderCode() {
  $('codeText').textContent = code;
  $('codeField').classList.toggle('active', code.length > 0);
}

function clearCode() {
  clearTimeout(codeTimer);
  code = '';
  entry = null;
  $('entryError').textContent = '';
  renderCode();
}

function typeCode(ch) {
  if (code.length >= 7) return;
  code += ch;
  $('entryError').textContent = '';
  renderCode();
  clearTimeout(codeTimer);

  const typed = code;
  const mine = { found: Promise.resolve(null) };
  entry = mine;
  codeTimer = setTimeout(() => {
    // Let an in-flight lookup finish so the card still appears.
    mine.found.then(() => { if (entry === mine) clearCode(); });
  }, CLEAR_DELAY);
  if (typed.length < 4) return;
  mine.found = api('api/lookup?code=' + encodeURIComponent(typed)).then((c) => {
    if (entry === mine) setCard(c);
    return c;
  }).catch((err) => {
    if (entry === mine) {
      $('entryError').textContent = err.status === 404 ? `No card found for ${typed}` : err.message;
    }
    return null;
  });
}

let imageId = null;
function setCard(c) {
  card = c;
  $('cardInfo').classList.toggle('hidden', !c);
  $('emptyInfo').classList.toggle('hidden', !!c || searching);
  if (!c) {
    imageId = null;
    $('cardImage').classList.add('hidden');
    $('imageNote').classList.remove('hidden');
    $('imageNote').textContent = 'No card selected';
    $('imageCaption').textContent = '';
    return;
  }
  $('cardName').textContent = c.name;
  const meta = [`${c.setCode} ${c.number}`, c.setName];
  if (c.variant) meta.push(c.variant);
  else if (c.rarity) meta.push(c.rarity);
  $('cardMeta').textContent = meta.join('  |  ');
  $('masterChip').textContent = `Master: ${c.master}`;
  $('folderChip').textContent = `This folder: ${c.folder}`;
  $('priceChip').classList.toggle('hidden', !c.price);
  $('priceChip').textContent = c.price ? money(c.price) : '';
  $('foilChip').classList.toggle('hidden', !c.foilPrice);
  $('foilChip').textContent = c.foilPrice ? `Foil ${money(c.foilPrice)}` : '';
  $('imageCaption').textContent = `${c.setCode} ${c.number} - ${c.name}`;

  if (imageId !== c.id) {
    imageId = c.id;
    const img = $('cardImage');
    const note = $('imageNote');
    img.classList.add('hidden');
    note.classList.remove('hidden');
    if (!c.image) {
      note.textContent = 'No image available';
      return;
    }
    note.textContent = 'Downloading image...';
    img.onload = () => {
      if (imageId !== c.id) return;
      img.classList.remove('hidden');
      note.classList.add('hidden');
    };
    img.onerror = () => {
      if (imageId !== c.id) return;
      note.textContent = 'Image unavailable';
    };
    img.src = 'image?id=' + encodeURIComponent(c.id);
  }
}

let flashTimer;
function flash(text) {
  const el = $('flash');
  el.textContent = text;
  el.classList.add('on');
  clearTimeout(flashTimer);
  flashTimer = setTimeout(() => el.classList.remove('on'), 700);
}

function adjust(delta) {
  if (searching) {
    const wait = pendingSearch;
    return enqueue(async () => {
      await wait;
      const target = results[resultIndex];
      if (target) await applyAdjust(target, delta);
    });
  }
  const mine = entry;
  return enqueue(async () => {
    if (mine) {
      const found = await mine.found;
      if (!found) return;
      if (entry === mine) clearCode();
      await applyAdjust(found, delta);
    } else if (card) {
      await applyAdjust(card, delta);
    }
  });
}

async function applyAdjust(target, delta) {
  const res = await api('api/adjust', { id: target.id, delta });
  setState(res.state);
  if (card && card.id === res.card.id) setCard(res.card);
  if (searching) {
    results = results.map((r) => (r.id === res.card.id ? res.card : r));
    renderResults();
  }
  if (delta > 0) flash('+1');
  else if (res.card.folder < target.folder || res.card.master < target.master) flash('-1');
  else flash('None in this folder');
}

async function reloadCard() {
  if (!card) return;
  const id = card.id;
  const c = await api('api/card?id=' + encodeURIComponent(id));
  if (card && card.id === id) setCard(c);
}

// Name search

function startSearch() {
  clearCode();
  searching = true;
  results = [];
  resultIndex = 0;
  $('inputLabel').textContent = 'CARD NAME';
  $('codeField').classList.add('hidden');
  const input = $('searchField');
  input.classList.remove('hidden');
  input.value = '';
  $('results').classList.remove('hidden');
  renderResults();
  renderHint();
  renderKeys();
  setCard(card);
  input.focus();
}

function endSearch() {
  searching = false;
  searchSeq++;
  results = [];
  $('inputLabel').textContent = 'CARD CODE';
  $('searchField').classList.add('hidden');
  $('searchField').blur();
  $('codeField').classList.remove('hidden');
  $('results').classList.add('hidden');
  renderHint();
  renderKeys();
  setCard(card);
}

function runSearch() {
  const q = $('searchField').value.trim();
  const seq = ++searchSeq;
  if (!q) {
    results = [];
    resultIndex = 0;
    renderResults();
    pendingSearch = Promise.resolve();
    return;
  }
  pendingSearch = api('api/search?q=' + encodeURIComponent(q)).then((found) => {
    if (seq !== searchSeq) return;
    results = found;
    resultIndex = 0;
    renderResults();
    if (results[0]) setCard(results[0]);
  }).catch((err) => showError(err.message));
}

function renderResults() {
  const box = $('results');
  if (!results.length) {
    const q = $('searchField').value.trim();
    const el = document.createElement('div');
    el.className = 'result muted';
    el.textContent = q ? 'No matching cards' : '';
    box.replaceChildren(...(q ? [el] : []));
    return;
  }
  box.replaceChildren(...results.map((c, i) => {
    const row = document.createElement('div');
    row.className = 'result' + (i === resultIndex ? ' sel' : '');
    const name = document.createElement('span');
    name.className = 'grow';
    name.textContent = c.variant ? `${c.name} (${c.variant})` : c.name;
    const num = document.createElement('span');
    num.className = 'muted';
    num.textContent = `${c.setCode} ${c.collector}`;
    const owned = document.createElement('span');
    owned.className = 'count ' + (c.master ? 'owned' : 'muted');
    owned.textContent = `x${c.master}`;
    row.append(name, num, owned);
    row.addEventListener('mousedown', (e) => {
      e.preventDefault();
      chooseResult(i);
    });
    return row;
  }));
  const sel = box.querySelector('.sel');
  if (sel) sel.scrollIntoView({ block: 'nearest' });
}

function chooseResult(i) {
  if (!results.length) return;
  resultIndex = Math.max(0, Math.min(results.length - 1, i));
  renderResults();
  setCard(results[resultIndex]);
}

$('searchField').addEventListener('input', runSearch);

// Folders

function openFolders() {
  clearCode();
  if (searching) endSearch();
  view = 'folders';
  folderIndex = Math.max(0, state.folders.findIndex((f) => f.id === state.current));
  deleteArmed = 0;
  $('folderMsg').textContent = '';
  $('modal').classList.remove('hidden');
  renderFolders();
}

function closeFolders() {
  stopEditing();
  view = 'main';
  $('modal').classList.add('hidden');
}

function renderFolders() {
  folderIndex = Math.max(0, Math.min(folderIndex, state.folders.length - 1));
  $('folderRows').replaceChildren(...state.folders.map((f, i) => {
    const row = document.createElement('div');
    row.className = 'folderRow' + (i === folderIndex ? ' sel' : '');
    const name = document.createElement('span');
    name.textContent = f.name + (f.id === state.current ? '  (current)' : '');
    const count = document.createElement('span');
    count.textContent = plural(f.count);
    row.append(name, count);
    row.addEventListener('click', () => {
      folderIndex = i;
      deleteArmed = 0;
      renderFolders();
    });
    row.addEventListener('dblclick', () => useFolder(f.id));
    return row;
  }));
  const sel = $('folderRows').querySelector('.sel');
  if (sel) sel.scrollIntoView({ block: 'nearest' });
}

function folderAction(action, id, name) {
  return enqueue(async () => {
    const res = await api('api/folders', { action, id, name });
    setState(res.state);
    if (action === 'new') {
      folderIndex = state.folders.findIndex((f) => f.id === res.id);
      renderFolders();
    }
    await reloadCard();
    return res;
  });
}

function useFolder(id) {
  closeFolders();
  folderAction('use', id);
}

function startEditing(kind) {
  const f = state.folders[folderIndex];
  if (kind === 'rename' && f.id === 1) {
    $('folderMsg').textContent = 'Master Bulk cannot be renamed';
    return;
  }
  editing = kind;
  $('nameLabel').textContent = kind === 'new' ? 'New folder:' : 'Rename to:';
  $('nameEditor').classList.remove('hidden');
  const input = $('nameInput');
  input.value = kind === 'rename' ? f.name : '';
  input.focus();
  input.select();
}

function stopEditing() {
  editing = null;
  $('nameEditor').classList.add('hidden');
  $('nameInput').blur();
}

function folderKey(e) {
  const f = state.folders[folderIndex];
  const key = e.key;
  if (editing) {
    if (key === 'Enter') {
      e.preventDefault();
      const kind = editing;
      const name = $('nameInput').value;
      stopEditing();
      $('folderMsg').textContent = '';
      folderAction(kind, f.id, name);
    } else if (key === 'Escape') {
      e.preventDefault();
      stopEditing();
    }
    return;
  }
  e.preventDefault();
  $('folderMsg').classList.remove('ok');
  if (key !== 'Delete') {
    deleteArmed = 0;
    $('folderMsg').textContent = '';
  }
  switch (key.toLowerCase()) {
    case 'arrowup': folderIndex--; renderFolders(); break;
    case 'arrowdown': folderIndex++; renderFolders(); break;
    case 'enter': useFolder(f.id); break;
    case 'escape': case 'f': closeFolders(); break;
    case 'n': startEditing('new'); break;
    case 'r': startEditing('rename'); break;
    case 'u':
      if (f.id === 1) { $('folderMsg').textContent = 'Master Bulk is already the master folder'; break; }
      folderAction('dump', f.id).then((res) => {
        if (!res) return;
        $('folderMsg').classList.add('ok');
        $('folderMsg').textContent = `Moved ${plural(f.count)} from ${f.name} to Master Bulk`;
      });
      break;
    case 'delete':
      if (e.repeat) break;
      if (f.id === 1) { $('folderMsg').textContent = 'Master Bulk cannot be deleted'; break; }
      if (deleteArmed === f.id) {
        deleteArmed = 0;
        $('folderMsg').textContent = '';
        folderAction('delete', f.id);
      } else {
        deleteArmed = f.id;
        $('folderMsg').textContent = `Press Delete again to delete ${f.name} and its ${plural(f.count)}`;
      }
      break;
    case 'l': openList(f.id, 'folders'); break;
  }
}

// List

let listData = null;
let listIndex = 0;

function openList(id, from) {
  clearCode();
  if (searching) endSearch();
  enqueue(async () => {
    const res = await api('api/list', { id: id || state.current });
    let copied = res.copied;
    if (!copied && navigator.clipboard) {
      try { await navigator.clipboard.writeText(res.path); copied = true; } catch { copied = false; }
    }
    listReturn = from || 'main';
    view = 'list';
    $('modal').classList.add('hidden');
    $('main').classList.add('hidden');
    $('list').classList.remove('hidden');
    listIndex = 0;
    $('rows').scrollTop = 0;
    renderList(res);
    const labels = ['Up / Down: select', 'Left / Right: -1 / +1', 'Page Up / Down: jump', 'Esc: back',
      copied ? 'File path copied to clipboard' : `File: ${res.file}`];
    $('listKeys').replaceChildren(...labels.map((t) => {
      const el = document.createElement('span');
      el.textContent = t;
      return el;
    }));
  });
}

function renderList(res) {
  listData = res;
  $('listTitle').textContent = `${res.folder.name}  -  ${res.folder.count} card(s)`;
  const value = res.cards.reduce((sum, c) => sum + unitPrice(c) * c.quantity, 0);
  const unique = new Set(res.cards.map((c) => c.id)).size;
  $('listValue').textContent = res.cards.length ? `${unique} unique · ${money(value)}` : '';
  $('listPath').textContent = res.path;
  const rows = $('rows');
  const top = rows.scrollTop;
  if (!res.lines.length) {
    const el = document.createElement('div');
    el.className = 'row empty';
    el.textContent = 'This folder is empty.';
    rows.replaceChildren(el);
    return;
  }
  let position = 1;
  rows.replaceChildren(...res.lines.map((line, i) => {
    const el = document.createElement('div');
    el.className = 'row';
    const pos = document.createElement('span');
    pos.className = 'pos';
    pos.textContent = position;
    position += res.cards[i].quantity;
    el.append(pos, line);
    el.addEventListener('click', () => selectRow(i));
    return el;
  }));
  rows.scrollTop = top;
  selectRow(listIndex);
}

function selectRow(i) {
  const rows = $('rows');
  const count = listData.lines.length;
  if (!count) return;
  const prev = rows.children[listIndex];
  if (prev) prev.classList.remove('sel');
  listIndex = Math.max(0, Math.min(count - 1, i));
  const row = rows.children[listIndex];
  row.classList.add('sel');
  row.scrollIntoView({ block: 'nearest' });
}

function changeRow(delta) {
  const target = listData.cards[listIndex];
  if (!target) return;
  const folder = listData.folder.id;
  enqueue(async () => {
    if (!listData.cards.some((c) => c.entryId === target.entryId)) return;
    const res = await api('api/entry', { folder, entry: target.entryId, delta });
    setState(res.state);
    if (view !== 'list' || listData.folder.id !== folder) return;
    const selected = listData.cards[listIndex];
    const at = selected ? res.cards.findIndex((c) => c.entryId === selected.entryId) : -1;
    if (at >= 0) listIndex = at;
    renderList(res);
  });
}

function closeList() {
  $('list').classList.add('hidden');
  $('main').classList.remove('hidden');
  view = listReturn;
  if (view === 'folders') {
    $('modal').classList.remove('hidden');
    renderFolders();
  }
  enqueue(reloadCard);
}

function listKey(e) {
  const rows = $('rows');
  const rowHeight = rows.firstElementChild ? rows.firstElementChild.offsetHeight || 26 : 26;
  const page = Math.max(1, Math.floor(rows.clientHeight / rowHeight) - 1);
  switch (e.key) {
    case 'ArrowUp': selectRow(listIndex - 1); break;
    case 'ArrowDown': selectRow(listIndex + 1); break;
    case 'ArrowLeft': if (!e.repeat) changeRow(-1); break;
    case 'ArrowRight': changeRow(1); break;
    case 'PageUp': selectRow(listIndex - page); break;
    case 'PageDown': selectRow(listIndex + page); break;
    case 'Home': selectRow(0); break;
    case 'End': selectRow(listData.lines.length - 1); break;
    case 'Escape': case 'l': case 'L': closeList(); break;
    default:
      if (e.ctrlKey && e.key.toLowerCase() === 'c') return;
  }
  e.preventDefault();
}

// Input routing

function mainKey(e) {
  const key = e.key;
  if (searching) {
    switch (key) {
      case 'Enter': e.preventDefault(); if (!e.repeat) adjust(1); break;
      case 'Delete': e.preventDefault(); if (!e.repeat) adjust(-1); break;
      case 'ArrowUp': e.preventDefault(); chooseResult(resultIndex - 1); break;
      case 'ArrowDown': e.preventDefault(); chooseResult(resultIndex + 1); break;
      case 'Escape': case 'Tab': e.preventDefault(); endSearch(); break;
      default:
        if (document.activeElement !== $('searchField')) $('searchField').focus();
    }
    return;
  }
  if (e.ctrlKey && key.toLowerCase() === 'f') { e.preventDefault(); startSearch(); return; }
  if (e.ctrlKey || e.altKey || e.metaKey) return;
  e.preventDefault();

  switch (key) {
    case 'Enter': if (!e.repeat) adjust(1); return;
    case 'Delete': if (!e.repeat) adjust(-1); return;
    case 'Backspace': case '.': case 'Escape': clearCode(); return;
    case '/': case 'Tab': startSearch(); return;
  }
  if (key.length !== 1) return;
  const lower = key.toLowerCase();
  if (!code && lower === 'f') { openFolders(); return; }
  if (!code && lower === 'l') { openList(); return; }
  if (/^[0-9a-z*]$/i.test(key)) typeCode(key);
}

document.addEventListener('keydown', (e) => {
  if (/^F\d+$/.test(e.key) || (e.ctrlKey && ['r', 'p', 'g', 'u', 'j'].includes(e.key.toLowerCase()))) {
    e.preventDefault();
    return;
  }
  if (view === 'folders') folderKey(e);
  else if (view === 'list') listKey(e);
  else if (view === 'decks') deckKey(e);
  else mainKey(e);
});

document.addEventListener('click', (e) => {
  const btn = e.target.closest('[data-action]');
  if (!btn) return;
  btn.blur();
  switch (btn.dataset.action) {
    case 'add': adjust(1); break;
    case 'remove': adjust(-1); break;
    case 'folders': openFolders(); break;
    case 'list': openList(); break;
    case 'search': searching ? endSearch() : startSearch(); break;
  }
});

$('modal').addEventListener('mousedown', (e) => {
  if (e.target === $('modal')) closeFolders();
});

$('status').addEventListener('click', async (e) => {
  e.currentTarget.blur();
  $('status').textContent = 'Updating card data from riftbound.gg...';
  try {
    setState(await api('api/refresh', {}));
    await reloadCard();
  } catch (err) {
    showError(err.message);
  }
});

function poll() {
  queue = queue.then(async () => {
    const next = await api('api/state');
    if (setState(next)) await reloadCard();
    if (view === 'decks' && next.folders) {
      const total = next.folders.reduce((n, f) => n + f.count, 0);
      if (total !== deckPlan.inventory) loadDecks();
    }
  }).catch(() => { /* keep the last known state */ });
}

async function init() {
  renderKeys();
  renderHint();
  setState(await api('api/state'));
  setInterval(poll, 5000);
}

init().catch((err) => showError(err.message));
