// Package store persists the card catalog and the user's folders in SQLite.
package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	_ "modernc.org/sqlite"

	"riftboundbulksorter/internal/catalog"
	"riftboundbulksorter/internal/decks"
)

// MasterID is the folder that every other folder counts toward.
const MasterID int64 = 1

const schema = `
CREATE TABLE IF NOT EXISTS sets (
	number INTEGER PRIMARY KEY,
	code   TEXT NOT NULL,
	name   TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS cards (
	id         TEXT PRIMARY KEY,
	set_number INTEGER NOT NULL,
	name       TEXT NOT NULL,
	number     TEXT NOT NULL,
	collector  TEXT NOT NULL,
	code       TEXT NOT NULL,
	variant    TEXT NOT NULL DEFAULT '',
	rarity     TEXT NOT NULL DEFAULT '',
	type       TEXT NOT NULL DEFAULT '',
	image      TEXT NOT NULL DEFAULT '',
	price      REAL NOT NULL DEFAULT 0,
	foil_price REAL NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS cards_code ON cards(set_number, code);
CREATE TABLE IF NOT EXISTS folders (
	id   INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL UNIQUE COLLATE NOCASE
);
CREATE TABLE IF NOT EXISTS entries (
	id        INTEGER PRIMARY KEY AUTOINCREMENT,
	folder_id INTEGER NOT NULL REFERENCES folders(id) ON DELETE CASCADE,
	card_id   TEXT NOT NULL REFERENCES cards(id),
	quantity  INTEGER NOT NULL CHECK (quantity > 0)
);
CREATE INDEX IF NOT EXISTS entries_card ON entries(card_id);
CREATE INDEX IF NOT EXISTS entries_folder ON entries(folder_id, id);
CREATE TABLE IF NOT EXISTS settings (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS decks (
	id   TEXT PRIMARY KEY,
	data TEXT NOT NULL
);
INSERT OR IGNORE INTO folders(id, name) VALUES (1, 'Master Bulk');
`

// Store is the SQLite-backed inventory.
type Store struct {
	db *sql.DB
}

// Open opens or creates the database at path.
func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	// One connection keeps the pragmas below in effect for every query.
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA foreign_keys = ON; PRAGMA busy_timeout = 5000; PRAGMA journal_mode = WAL;` + schema); err != nil {
		db.Close()
		return nil, err
	}
	s := &Store{db: db}
	if err := s.migrateInventory(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) tx(fn func(*sql.Tx) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

func (s *Store) setting(key string) string {
	var v string
	s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	return v
}

func setSetting(tx *sql.Tx, key, value string) error {
	_, err := tx.Exec(`INSERT INTO settings(key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// SeedCatalog loads the bundled snapshot on first launch.
func (s *Store) SeedCatalog(c catalog.Catalog) error {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM cards`).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	return s.saveCatalog(c, time.Time{})
}

// SaveCatalog stores a freshly downloaded catalog. Cards that disappear from
// the source are kept so existing inventory stays intact.
func (s *Store) SaveCatalog(c catalog.Catalog, at time.Time) error {
	return s.saveCatalog(c, at)
}

func (s *Store) saveCatalog(c catalog.Catalog, at time.Time) error {
	return s.tx(func(tx *sql.Tx) error {
		for _, set := range c.Sets {
			if _, err := tx.Exec(`INSERT INTO sets(number, code, name) VALUES (?, ?, ?)
				ON CONFLICT(number) DO UPDATE SET code = excluded.code, name = excluded.name`,
				set.Number, set.Code, set.Name); err != nil {
				return err
			}
		}
		stmt, err := tx.Prepare(`INSERT INTO cards(id, set_number, name, number, collector, code, variant, rarity, type, image, price, foil_price)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET set_number = excluded.set_number, name = excluded.name,
			number = excluded.number, collector = excluded.collector, code = excluded.code,
			variant = excluded.variant, rarity = excluded.rarity, type = excluded.type,
			image = excluded.image, price = excluded.price, foil_price = excluded.foil_price`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, card := range c.Cards {
			if _, err := stmt.Exec(card.ID, card.Set, card.Name, card.Number, card.Collector, card.Code,
				card.Variant, card.Rarity, card.Type, card.Image, card.Price, card.FoilPrice); err != nil {
				return err
			}
		}
		if at.IsZero() {
			return nil
		}
		return setSetting(tx, "catalog_updated", strconv.FormatInt(at.Unix(), 10))
	})
}

// CatalogUpdated returns when the catalog was last downloaded.
func (s *Store) CatalogUpdated() time.Time {
	n, err := strconv.ParseInt(s.setting("catalog_updated"), 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(n, 0)
}

func (s *Store) Sets() ([]catalog.Set, error) {
	rows, err := s.db.Query(`SELECT number, code, name FROM sets ORDER BY number`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []catalog.Set
	for rows.Next() {
		var set catalog.Set
		if err := rows.Scan(&set.Number, &set.Code, &set.Name); err != nil {
			return nil, err
		}
		out = append(out, set)
	}
	return out, rows.Err()
}

// CardView is a card together with how many copies the user has.
type CardView struct {
	catalog.Card
	SetCode string `json:"setCode"`
	SetName string `json:"setName"`
	Master  int    `json:"master"`
	Folder  int    `json:"folder"`
}

const cardSelect = `SELECT c.id, c.set_number, c.name, c.number, c.collector, c.code, c.variant, c.rarity, c.type,
	c.image, c.price, c.foil_price, s.code, s.name,
	COALESCE((SELECT SUM(quantity) FROM entries i WHERE i.card_id = c.id), 0),
	COALESCE((SELECT SUM(quantity) FROM entries i WHERE i.card_id = c.id AND i.folder_id = ?), 0)
	FROM cards c JOIN sets s ON s.number = c.set_number `

func (s *Store) cards(folder int64, where string, args ...any) ([]CardView, error) {
	rows, err := s.db.Query(cardSelect+where, append([]any{folder}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CardView{}
	for rows.Next() {
		var c CardView
		if err := rows.Scan(&c.ID, &c.Set, &c.Name, &c.Number, &c.Collector, &c.Code, &c.Variant, &c.Rarity,
			&c.Type, &c.Image, &c.Price, &c.FoilPrice, &c.SetCode, &c.SetName, &c.Master, &c.Folder); err != nil {
			return nil, err
		}
		if folder == MasterID {
			c.Folder = c.Master
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

var ErrNotFound = errors.New("not found")

func one(cards []CardView, err error) (CardView, error) {
	if err != nil {
		return CardView{}, err
	}
	if len(cards) == 0 {
		return CardView{}, ErrNotFound
	}
	return cards[0], nil
}

func (s *Store) Card(folder int64, id string) (CardView, error) {
	return one(s.cards(folder, `WHERE c.id = ?`, id))
}

// Lookup finds the card for a typed code such as "0041".
func (s *Store) Lookup(folder int64, input string) (CardView, error) {
	code, set, ok := catalog.ParseInput(input)
	if !ok {
		return CardView{}, ErrNotFound
	}
	return one(s.cards(folder, `WHERE c.set_number = ? AND c.code = ? ORDER BY c.id LIMIT 1`, set, code))
}

func fold(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else if unicode.IsSpace(r) || r == '-' {
			b.WriteRune(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// Search finds cards by name, listing owned copies first.
func (s *Store) Search(folder int64, query string, limit int) ([]CardView, error) {
	q := fold(query)
	if q == "" {
		return []CardView{}, nil
	}
	all, err := s.cards(folder, ``)
	if err != nil {
		return nil, err
	}
	words := strings.Fields(q)
	type hit struct {
		card CardView
		rank int
	}
	var hits []hit
	for _, c := range all {
		name := fold(c.Name)
		match := true
		for _, w := range words {
			if !strings.Contains(name, w) {
				match = false
				break
			}
		}
		if !match {
			continue
		}
		rank := 2
		if name == q {
			rank = 0
		} else if strings.HasPrefix(name, q) {
			rank = 1
		}
		if c.Master == 0 {
			rank += 3
		}
		hits = append(hits, hit{c, rank})
	}
	sort.Slice(hits, func(i, j int) bool {
		a, b := hits[i], hits[j]
		if a.rank != b.rank {
			return a.rank < b.rank
		}
		if a.card.Name != b.card.Name {
			return a.card.Name < b.card.Name
		}
		if a.card.Set != b.card.Set {
			return a.card.Set < b.card.Set
		}
		return catalog.SortKey(a.card.Code) < catalog.SortKey(b.card.Code)
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	out := make([]CardView, len(hits))
	for i, h := range hits {
		out[i] = h.card
	}
	return out, nil
}

// Folder is a named group of cards.
type Folder struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Count int    `json:"count"`
}

func (s *Store) Folders() ([]Folder, error) {
	rows, err := s.db.Query(`SELECT f.id, f.name, COALESCE(SUM(i.quantity), 0)
		FROM folders f LEFT JOIN entries i ON i.folder_id = f.id
		GROUP BY f.id ORDER BY f.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Folder
	total := 0
	for rows.Next() {
		var f Folder
		if err := rows.Scan(&f.ID, &f.Name, &f.Count); err != nil {
			return nil, err
		}
		total += f.Count
		out = append(out, f)
	}
	for i := range out {
		if out[i].ID == MasterID {
			out[i].Count = total
		}
	}
	return out, rows.Err()
}

func (s *Store) folderExists(id int64) error {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM folders WHERE id = ?`, id).Scan(&n)
	if err != nil {
		return err
	}
	if n == 0 {
		return errors.New("that folder no longer exists")
	}
	return nil
}

// Current returns the folder cards are being sorted into.
func (s *Store) Current() int64 {
	id, err := strconv.ParseInt(s.setting("current_folder"), 10, 64)
	if err != nil || s.folderExists(id) != nil {
		return MasterID
	}
	return id
}

func (s *Store) SetCurrent(id int64) error {
	if err := s.folderExists(id); err != nil {
		return err
	}
	return s.tx(func(tx *sql.Tx) error {
		return setSetting(tx, "current_folder", strconv.FormatInt(id, 10))
	})
}

func cleanName(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		return "", errors.New("enter a folder name")
	}
	if len([]rune(name)) > 40 {
		return "", errors.New("folder names can be up to 40 characters")
	}
	return name, nil
}

func folderErr(err error) error {
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return errors.New("a folder with that name already exists")
	}
	return err
}

func (s *Store) CreateFolder(name string) (int64, error) {
	name, err := cleanName(name)
	if err != nil {
		return 0, err
	}
	res, err := s.db.Exec(`INSERT INTO folders(name) VALUES (?)`, name)
	if err != nil {
		return 0, folderErr(err)
	}
	return res.LastInsertId()
}

func (s *Store) RenameFolder(id int64, name string) error {
	if id == MasterID {
		return errors.New("Master Bulk cannot be renamed")
	}
	if err := s.folderExists(id); err != nil {
		return err
	}
	name, err := cleanName(name)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`UPDATE folders SET name = ? WHERE id = ?`, name, id)
	return folderErr(err)
}

// DeleteFolder removes a folder and the cards inside it.
func (s *Store) DeleteFolder(id int64) error {
	if id == MasterID {
		return errors.New("Master Bulk cannot be deleted")
	}
	if err := s.folderExists(id); err != nil {
		return err
	}
	_, err := s.db.Exec(`DELETE FROM folders WHERE id = ?`, id)
	return err
}

// migrateInventory moves rows from the older grouped inventory table into
// ordered entries.
func (s *Store) migrateInventory() error {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'inventory'`).Scan(&n); err != nil || n == 0 {
		return err
	}
	return s.tx(func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO entries(folder_id, card_id, quantity)
			SELECT folder_id, card_id, quantity FROM inventory ORDER BY rowid;
			DROP TABLE inventory;`)
		return err
	})
}

// DumpFolder moves every card in a folder into Master Bulk, keeping their order.
func (s *Store) DumpFolder(id int64) error {
	if id == MasterID {
		return errors.New("Master Bulk is already the master folder")
	}
	if err := s.folderExists(id); err != nil {
		return err
	}
	_, err := s.db.Exec(`UPDATE entries SET folder_id = ? WHERE folder_id = ?`, MasterID, id)
	return err
}

// Adjust adds a new entry for a card or removes its most recently added copy.
func (s *Store) Adjust(folder int64, cardID string, delta int) error {
	if delta != 1 && delta != -1 {
		return fmt.Errorf("invalid change %d", delta)
	}
	if err := s.folderExists(folder); err != nil {
		return err
	}
	return s.tx(func(tx *sql.Tx) error {
		var exists int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM cards WHERE id = ?`, cardID).Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			return ErrNotFound
		}
		if delta > 0 {
			_, err := tx.Exec(`INSERT INTO entries(folder_id, card_id, quantity) VALUES (?, ?, 1)`, folder, cardID)
			return err
		}
		var entry int64
		err := tx.QueryRow(`SELECT id FROM entries WHERE folder_id = ? AND card_id = ? ORDER BY id DESC LIMIT 1`, folder, cardID).Scan(&entry)
		if errors.Is(err, sql.ErrNoRows) && folder == MasterID {
			// Master Bulk includes subfolder copies, so fall back to one of those.
			err = tx.QueryRow(`SELECT id FROM entries WHERE card_id = ? ORDER BY id DESC LIMIT 1`, cardID).Scan(&entry)
		}
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		return changeEntry(tx, entry, -1)
	})
}

func changeEntry(tx *sql.Tx, id int64, delta int) error {
	var qty int
	err := tx.QueryRow(`SELECT quantity FROM entries WHERE id = ?`, id).Scan(&qty)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if qty+delta <= 0 {
		_, err = tx.Exec(`DELETE FROM entries WHERE id = ?`, id)
	} else {
		_, err = tx.Exec(`UPDATE entries SET quantity = quantity + ? WHERE id = ?`, delta, id)
	}
	return err
}

// AdjustEntry changes the quantity of one list entry. Reaching zero removes it.
func (s *Store) AdjustEntry(id int64, delta int) error {
	if delta != 1 && delta != -1 {
		return fmt.Errorf("invalid change %d", delta)
	}
	return s.tx(func(tx *sql.Tx) error { return changeEntry(tx, id, delta) })
}

// Entry is one position in a folder's list.
type Entry struct {
	CardView
	EntryID  int64 `json:"entryId"`
	Quantity int   `json:"quantity"`
}

// List returns a folder's entries, newest first. Master Bulk includes every folder.
func (s *Store) List(folder int64) ([]Entry, error) {
	if err := s.folderExists(folder); err != nil {
		return nil, err
	}
	scope, args := `WHERE folder_id = ?`, []any{folder}
	if folder == MasterID {
		scope, args = ``, nil
	}
	cards, err := s.cards(folder, `WHERE c.id IN (SELECT card_id FROM entries `+scope+`)`, args...)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]CardView, len(cards))
	for _, c := range cards {
		byID[c.ID] = c
	}
	rows, err := s.db.Query(`SELECT id, card_id, quantity FROM entries `+scope+` ORDER BY id DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Entry{}
	for rows.Next() {
		var e Entry
		var cardID string
		if err := rows.Scan(&e.EntryID, &cardID, &e.Quantity); err != nil {
			return nil, err
		}
		e.CardView = byID[cardID]
		out = append(out, e)
	}
	return out, rows.Err()
}

// SeedDecks loads the bundled event deck lists on first launch.
func (s *Store) SeedDecks(list []decks.Deck) error {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM decks`).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	return s.SaveDecks(list, time.Time{})
}

// SaveDecks replaces the stored event deck lists.
func (s *Store) SaveDecks(list []decks.Deck, at time.Time) error {
	return s.tx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`DELETE FROM decks`); err != nil {
			return err
		}
		stmt, err := tx.Prepare(`INSERT INTO decks(id, data) VALUES (?, ?)`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, d := range list {
			raw, err := json.Marshal(d)
			if err != nil {
				return err
			}
			if _, err := stmt.Exec(d.ID, string(raw)); err != nil {
				return err
			}
		}
		if at.IsZero() {
			return nil
		}
		return setSetting(tx, "decks_updated", strconv.FormatInt(at.Unix(), 10))
	})
}

// DecksUpdated returns when event deck lists were last downloaded.
func (s *Store) DecksUpdated() time.Time {
	n, err := strconv.ParseInt(s.setting("decks_updated"), 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(n, 0)
}

// Decks returns the stored event deck lists.
func (s *Store) Decks() ([]decks.Deck, error) {
	rows, err := s.db.Query(`SELECT data FROM decks`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []decks.Deck
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var d decks.Deck
		if err := json.Unmarshal([]byte(raw), &d); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// OwnedByName totals Master Bulk copies by normalized card name.
func (s *Store) OwnedByName() (map[string]decks.Owned, error) {
	rows, err := s.db.Query(`SELECT c.id, c.name, c.image, c.price, c.foil_price, SUM(e.quantity)
		FROM entries e JOIN cards c ON c.id = e.card_id
		GROUP BY c.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]decks.Owned{}
	for rows.Next() {
		var id, name, image string
		var price, foil float64
		var qty int
		if err := rows.Scan(&id, &name, &image, &price, &foil, &qty); err != nil {
			return nil, err
		}
		key := decks.Norm(name)
		cur := out[key]
		cur.Qty += qty
		unit := price
		if unit == 0 {
			unit = foil
		}
		if cur.ID == "" || (unit > 0 && (cur.Price == 0 || unit < cur.Price)) {
			cur.Price = unit
			cur.Image = image
			cur.ID = id
		}
		out[key] = cur
	}
	return out, rows.Err()
}

// CatalogByName returns one catalog printing for each normalized card name.
func (s *Store) CatalogByName() (map[string]decks.Owned, error) {
	rows, err := s.db.Query(`SELECT id, name, image, price, foil_price FROM cards`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]decks.Owned{}
	for rows.Next() {
		var id, name, image string
		var price, foil float64
		if err := rows.Scan(&id, &name, &image, &price, &foil); err != nil {
			return nil, err
		}
		key := decks.Norm(name)
		unit := price
		if unit == 0 {
			unit = foil
		}
		cur, ok := out[key]
		if !ok || (unit > 0 && (cur.Price == 0 || unit < cur.Price)) {
			out[key] = decks.Owned{Price: unit, Image: image, ID: id}
		} else {
			out[key] = cur
		}
	}
	return out, rows.Err()
}
