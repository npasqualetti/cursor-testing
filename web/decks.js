'use strict';

let deckPlan = { decks: [] };
let deckIndex = 0;

function showTab(name) {
  if (name === 'decks') {
    clearCode();
    if (searching) endSearch();
    view = 'decks';
    $('main').classList.add('hidden');
    $('list').classList.add('hidden');
    $('decks').classList.remove('hidden');
    loadDecks();
    return;
  }
  view = 'main';
  $('decks').classList.add('hidden');
  $('main').classList.remove('hidden');
}

async function loadDecks() {
  $('deckSummary').textContent = 'Checking championship decks against your bulk…';
  try {
    deckPlan = await api('api/decks');
    if (deckIndex >= deckPlan.decks.length) deckIndex = 0;
    renderDecks();
  } catch (err) {
    $('deckSummary').textContent = err.message;
  }
}

function renderDecks() {
  const ready = deckPlan.decks.filter((d) => d.canBuild > 0);
  const builds = ready.reduce((n, d) => n + d.canBuild, 0);
  $('deckInventory').textContent = `${deckPlan.inventory || 0} cards in bulk`;
  $('deckSummary').textContent = deckPlan.decks.length
    ? `${ready.length} ${ready.length === 1 ? 'list' : 'lists'} can be built now, ${builds} ${builds === 1 ? 'copy' : 'copies'} in total. Ranked by recent event results.`
    : 'No event deck lists are loaded yet.';
  const rows = $('deckRows');
  rows.replaceChildren(...deckPlan.decks.slice(0, 80).map((d, i) => {
    const row = document.createElement('div');
    row.className = 'deckRow' + (i === deckIndex ? ' sel' : '');
    const name = document.createElement('div');
    name.className = 'name';
    name.textContent = d.legend || d.champion || d.player;
    const meta = document.createElement('div');
    meta.className = 'meta';
    const place = d.place ? `#${d.place}` : 'unplaced';
    meta.textContent = `${d.event} · ${place} · ${d.player}`;
    const status = document.createElement('div');
    status.className = d.canBuild ? 'ready' : 'need';
    status.textContent = d.canBuild
      ? `Can build ${d.canBuild}`
      : d.complete ? 'Cards available, reserved for a higher deck' : `${d.missing} ${d.missing === 1 ? 'card' : 'cards'} short`;
    row.append(name, meta, status);
    row.addEventListener('click', () => {
      deckIndex = i;
      renderDecks();
    });
    return row;
  }));
  const sel = rows.querySelector('.sel');
  if (sel) sel.scrollIntoView({ block: 'nearest' });
  renderDeckDetail(deckPlan.decks[deckIndex]);
  $('deckKeys').replaceChildren(...[
    'Up / Down: select',
    'S: save deck image',
    'W: want-to-buy list',
    'Esc: sorter',
  ].map((t) => {
    const el = document.createElement('span');
    el.textContent = t;
    return el;
  }));
}

function renderDeckDetail(deck) {
  const box = $('deckDetail');
  if (!deck) {
    box.innerHTML = '<div class="empty">Select a deck to see what you still need.</div>';
    return;
  }
  box.replaceChildren();
  const title = document.createElement('h2');
  title.textContent = deck.legend || deck.player;
  const meta = document.createElement('div');
  meta.className = 'muted';
  meta.textContent = `${deck.kind} · ${deck.event} · ${deck.eventDate || ''} · ${deck.player}${deck.place ? ' · #' + deck.place : ''}`;
  const note = document.createElement('div');
  note.style.marginTop = '8px';
  note.textContent = deck.canBuild
    ? `You can build ${deck.canBuild} ${deck.canBuild === 1 ? 'copy' : 'copies'} from the cards still unassigned.`
    : deck.complete
      ? 'You own every card, but higher-ranked decks use them first.'
      : `Missing ${deck.missing} of ${deck.needed} cards. Buying the rest is about $${deck.buildCost.toFixed(2)}.`;
  const actions = document.createElement('div');
  actions.className = 'deckActions';
  if (deck.complete) {
    actions.append(actionButton('Save deck image', () => saveDeckImage(deck)));
  }
  if (deck.missing) {
    actions.append(actionButton('Copy want-to-buy list', () => saveWantList(deck)));
  }
  const lines = document.createElement('div');
  for (const card of deck.cards) {
    const line = document.createElement('div');
    line.className = 'needLine' + (card.missing ? ' missing' : '');
    line.textContent = `${card.qty} ${card.name}`;
    const right = document.createElement('span');
    right.textContent = card.missing ? `need ${card.missing}` : 'have';
    line.append(right);
    lines.append(line);
  }
  box.append(title, meta, note, actions, lines);
}

function actionButton(label, fn) {
  const b = document.createElement('button');
  b.textContent = label;
  b.addEventListener('click', fn);
  return b;
}

function wantText(deck) {
  const lines = [
    `WTB - ${deck.legend || deck.player}`,
    `${deck.event}${deck.place ? ' #' + deck.place : ''}`,
    '',
  ];
  for (const card of deck.cards) {
    if (card.missing) lines.push(`${card.missing} ${card.name}`);
  }
  return lines.join('\n');
}

async function saveWantList(deck) {
  const text = wantText(deck);
  const res = await api('api/decks/export', { name: `${deck.legend || 'deck'} ${deck.player} ${deck.place || ''}`, text });
  if (!res.copied && navigator.clipboard) {
    try { await navigator.clipboard.writeText(text); } catch { /* show the list anyway */ }
  }
  const box = document.createElement('div');
  box.className = 'wantBox';
  box.textContent = text + (res.path ? `\n\nSaved to ${res.path}` : '');
  $('deckDetail').append(box);
}

async function saveDeckImage(deck) {
  const canvas = document.createElement('canvas');
  canvas.width = 1080;
  canvas.height = 1350;
  const ctx = canvas.getContext('2d');
  ctx.fillStyle = '#10111a';
  ctx.fillRect(0, 0, canvas.width, canvas.height);
  ctx.fillStyle = '#c9a45c';
  ctx.font = '700 42px Consolas, monospace';
  ctx.fillText(deck.legend || 'Deck list', 48, 80);
  ctx.fillStyle = '#9aa1b5';
  ctx.font = '24px Consolas, monospace';
  ctx.fillText(`${deck.event}  ·  #${deck.place || '-'}  ·  ${deck.player}`, 48, 124);
  ctx.fillStyle = '#e6e8ef';
  ctx.font = '22px Consolas, monospace';
  let y = 180;
  const col = (cards, x, title) => {
    ctx.fillStyle = '#c9a45c';
    ctx.fillText(title, x, y);
    ctx.fillStyle = '#e6e8ef';
    let yy = y + 36;
    for (const card of cards) {
      ctx.fillText(`${card.qty}  ${card.name}`.slice(0, 42), x, yy);
      yy += 28;
    }
    return yy;
  };
  const left = [{ qty: 1, name: deck.legend }, { qty: 1, name: deck.champion }, ...deck.main];
  col(left.filter((c) => c.name), 48, 'MAIN');
  let y2 = col(deck.battlefields || [], 560, 'BATTLEFIELDS');
  y = y2 + 24;
  col(deck.runes || [], 560, 'RUNES');
  ctx.fillStyle = '#9aa1b5';
  ctx.font = '20px Consolas, monospace';
  ctx.fillText('Built from tournament deck lists', 48, 1310);
  const res = await api('api/decks/export', {
    name: `${deck.legend || 'deck'} ${deck.player} ${deck.place || ''}`,
    png: canvas.toDataURL('image/png'),
  });
  const note = document.createElement('div');
  note.className = 'wantBox';
  note.textContent = `Deck image saved to ${res.path}`;
  $('deckDetail').append(note);
}

function deckKey(e) {
  if (e.key === 'Escape') {
    e.preventDefault();
    showTab('main');
    return;
  }
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault();
    deckIndex += e.key === 'ArrowDown' ? 1 : -1;
    deckIndex = Math.max(0, Math.min(deckPlan.decks.length - 1, deckIndex));
    renderDecks();
    return;
  }
  const deck = deckPlan.decks[deckIndex];
  if (!deck) return;
  if (e.key.toLowerCase() === 's' && deck.complete) {
    e.preventDefault();
    saveDeckImage(deck);
  }
  if (e.key.toLowerCase() === 'w' && deck.missing) {
    e.preventDefault();
    saveWantList(deck);
  }
}

document.addEventListener('click', (e) => {
  const tab = e.target.closest('[data-tab]');
  if (tab) showTab(tab.dataset.tab);
});
