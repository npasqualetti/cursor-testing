// Package app serves the sorter's user interface and its local API.
package app

import (
	"context"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"riftboundbulksorter/internal/catalog"
	"riftboundbulksorter/internal/decks"
	"riftboundbulksorter/internal/store"
)

// RefreshInterval is how often card data and prices are downloaded.
const RefreshInterval = time.Hour

type App struct {
	Store     *store.Store
	Dir       string
	UI        fs.FS
	Clipboard func(string) error
	Client    *http.Client
	Source    string

	token string

	mu         sync.Mutex
	refreshing bool
	refreshErr string
}

func New(st *store.Store, dir string, ui fs.FS) *App {
	b := make([]byte, 16)
	rand.Read(b)
	return &App{
		Store:  st,
		Dir:    dir,
		UI:     ui,
		Client: &http.Client{Timeout: 30 * time.Second},
		Source: catalog.DefaultSource,
		token:  hex.EncodeToString(b),
	}
}

// Path is the entry URL path, which carries this session's access token.
func (a *App) Path() string { return "/" + a.token + "/" }

func (a *App) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(a.UI))
	mux.HandleFunc("GET /api/state", a.state)
	mux.HandleFunc("GET /api/lookup", a.lookup)
	mux.HandleFunc("GET /api/card", a.card)
	mux.HandleFunc("GET /api/search", a.search)
	mux.HandleFunc("POST /api/adjust", a.adjust)
	mux.HandleFunc("POST /api/folders", a.folders)
	mux.HandleFunc("POST /api/list", a.list)
	mux.HandleFunc("POST /api/entry", a.entry)
	mux.HandleFunc("POST /api/refresh", a.refreshNow)
	mux.HandleFunc("GET /api/decks", a.deckPlan)
	mux.HandleFunc("POST /api/decks/export", a.deckExport)
	mux.HandleFunc("GET /image", a.image)

	prefix := a.Path()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(r.URL.Path) < len(prefix) || subtle.ConstantTimeCompare([]byte(r.URL.Path[:len(prefix)]), []byte(prefix)) != 1 {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		http.StripPrefix(strings.TrimSuffix(prefix, "/"), mux).ServeHTTP(w, r)
	})
}

// RunRefresher downloads card data now and then once an hour until ctx ends.
func (a *App) RunRefresher(ctx context.Context) {
	a.Refresh(ctx)
	t := time.NewTicker(RefreshInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			a.Refresh(ctx)
		}
	}
}

// Refresh downloads the latest card data and prices into the database.
func (a *App) Refresh(ctx context.Context) error {
	a.mu.Lock()
	if a.refreshing {
		a.mu.Unlock()
		return nil
	}
	a.refreshing = true
	a.mu.Unlock()

	c, err := catalog.Fetch(ctx, a.Client, a.Source)
	if err == nil {
		err = a.Store.SaveCatalog(c, time.Now())
	}
	if a.Source == catalog.DefaultSource {
		if list, derr := decks.Fetch(ctx, a.Client); derr == nil {
			if serr := a.Store.SaveDecks(list, time.Now()); serr != nil && err == nil {
				err = serr
			}
		} else if err == nil {
			err = derr
		}
	}

	a.mu.Lock()
	a.refreshing = false
	a.refreshErr = ""
	if err != nil {
		a.refreshErr = err.Error()
	}
	a.mu.Unlock()
	return err
}

type state struct {
	Folders    []store.Folder `json:"folders"`
	Current    int64          `json:"current"`
	Sets       []catalog.Set  `json:"sets"`
	Updated    int64          `json:"updated"`
	Refreshing bool           `json:"refreshing"`
	RefreshErr string         `json:"refreshErr,omitempty"`
}

func (a *App) loadState() (state, error) {
	folders, err := a.Store.Folders()
	if err != nil {
		return state{}, err
	}
	sets, err := a.Store.Sets()
	if err != nil {
		return state{}, err
	}
	st := state{Folders: folders, Current: a.Store.Current(), Sets: sets}
	if t := a.Store.CatalogUpdated(); !t.IsZero() {
		st.Updated = t.Unix()
	}
	a.mu.Lock()
	st.Refreshing, st.RefreshErr = a.refreshing, a.refreshErr
	a.mu.Unlock()
	return st, nil
}

func reply(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, store.ErrNotFound) {
			status = http.StatusNotFound
		}
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	json.NewEncoder(w).Encode(v)
}

func decode(r *http.Request, v any) error {
	return json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(v)
}

func (a *App) state(w http.ResponseWriter, r *http.Request) {
	st, err := a.loadState()
	reply(w, st, err)
}

func (a *App) lookup(w http.ResponseWriter, r *http.Request) {
	c, err := a.Store.Lookup(a.Store.Current(), r.URL.Query().Get("code"))
	reply(w, c, err)
}

func (a *App) card(w http.ResponseWriter, r *http.Request) {
	c, err := a.Store.Card(a.Store.Current(), r.URL.Query().Get("id"))
	reply(w, c, err)
}

func (a *App) search(w http.ResponseWriter, r *http.Request) {
	cards, err := a.Store.Search(a.Store.Current(), r.URL.Query().Get("q"), 30)
	reply(w, cards, err)
}

func (a *App) adjust(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID    string `json:"id"`
		Delta int    `json:"delta"`
	}
	if err := decode(r, &req); err != nil {
		reply(w, nil, err)
		return
	}
	folder := a.Store.Current()
	if err := a.Store.Adjust(folder, req.ID, req.Delta); err != nil {
		reply(w, nil, err)
		return
	}
	c, err := a.Store.Card(folder, req.ID)
	if err != nil {
		reply(w, nil, err)
		return
	}
	st, err := a.loadState()
	reply(w, map[string]any{"card": c, "state": st}, err)
}

func (a *App) folders(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Action string `json:"action"`
		ID     int64  `json:"id"`
		Name   string `json:"name"`
	}
	if err := decode(r, &req); err != nil {
		reply(w, nil, err)
		return
	}
	var err error
	id := req.ID
	switch req.Action {
	case "use":
		err = a.Store.SetCurrent(id)
	case "new":
		id, err = a.Store.CreateFolder(req.Name)
	case "rename":
		err = a.Store.RenameFolder(id, req.Name)
	case "delete":
		err = a.Store.DeleteFolder(id)
	case "dump":
		err = a.Store.DumpFolder(id)
	default:
		err = errors.New("unknown folder action")
	}
	if err != nil {
		reply(w, nil, err)
		return
	}
	st, err := a.loadState()
	reply(w, map[string]any{"id": id, "state": st}, err)
}

func (a *App) refreshNow(w http.ResponseWriter, r *http.Request) {
	a.Refresh(r.Context())
	st, err := a.loadState()
	reply(w, st, err)
}

var unsafeName = regexp.MustCompile(`[^a-z0-9]+`)

// ExportLine formats one entry for TCGplayer's mass entry importer.
func ExportLine(e store.Entry) string {
	return fmt.Sprintf("%d %s [%s] %s", e.Quantity, e.Name, e.SetCode, e.Collector)
}

type listView struct {
	Folder store.Folder  `json:"folder"`
	Lines  []string      `json:"lines"`
	Cards  []store.Entry `json:"cards"`
	File   string        `json:"file"`
	Path   string        `json:"path"`
	Copied bool          `json:"copied"`
	State  state         `json:"state"`
}

// writeList builds a folder's list and saves it as an export file.
func (a *App) writeList(id int64) (listView, error) {
	if id == 0 {
		id = a.Store.Current()
	}
	entries, err := a.Store.List(id)
	if err != nil {
		return listView{}, err
	}
	st, err := a.loadState()
	if err != nil {
		return listView{}, err
	}
	v := listView{Cards: entries, State: st, Lines: make([]string, len(entries))}
	for _, f := range st.Folders {
		if f.ID == id {
			v.Folder = f
		}
	}
	for i, e := range entries {
		v.Lines[i] = ExportLine(e)
	}
	slug := strings.Trim(unsafeName.ReplaceAllString(strings.ToLower(v.Folder.Name), "_"), "_")
	if slug == "" {
		slug = fmt.Sprintf("folder_%d", v.Folder.ID)
	}
	v.File = "riftbound_bulk_" + slug + ".txt"
	v.Path = filepath.Join(a.Dir, v.File)
	body := strings.Join(v.Lines, "\r\n")
	if body != "" {
		body += "\r\n"
	}
	return v, os.WriteFile(v.Path, []byte(body), 0o644)
}

func (a *App) list(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID int64 `json:"id"`
	}
	if err := decode(r, &req); err != nil {
		reply(w, nil, err)
		return
	}
	v, err := a.writeList(req.ID)
	if err == nil {
		v.Copied = a.Clipboard != nil && a.Clipboard(v.Path) == nil
	}
	reply(w, v, err)
}

func (a *App) entry(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Folder int64 `json:"folder"`
		Entry  int64 `json:"entry"`
		Delta  int   `json:"delta"`
	}
	if err := decode(r, &req); err != nil {
		reply(w, nil, err)
		return
	}
	if err := a.Store.AdjustEntry(req.Entry, req.Delta); err != nil {
		reply(w, nil, err)
		return
	}
	v, err := a.writeList(req.Folder)
	reply(w, v, err)
}

func (a *App) image(w http.ResponseWriter, r *http.Request) {
	c, err := a.Store.Card(store.MasterID, r.URL.Query().Get("id"))
	if err != nil || !catalog.AllowedImage(c.Image) {
		http.NotFound(w, r)
		return
	}
	sum := sha1.Sum([]byte(c.Image))
	dir := filepath.Join(a.Dir, "images")
	path := filepath.Join(dir, hex.EncodeToString(sum[:])+".img")
	data, err := os.ReadFile(path)
	if err != nil {
		data, err = a.download(r.Context(), c.Image)
		if err != nil {
			http.Error(w, "image unavailable", http.StatusBadGateway)
			return
		}
		if os.MkdirAll(dir, 0o755) == nil {
			tmp, err := os.CreateTemp(dir, "dl-*")
			if err == nil {
				tmp.Write(data)
				tmp.Close()
				if os.Rename(tmp.Name(), path) != nil {
					os.Remove(tmp.Name())
				}
			}
		}
	}
	w.Header().Set("Content-Type", http.DetectContentType(data))
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Write(data)
}

func (a *App) download(ctx context.Context, u string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "RiftboundBulkSorter/1.0")
	resp, err := a.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("image download: %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(http.DetectContentType(data), "image/") {
		return nil, errors.New("unexpected image content")
	}
	return data, nil
}

func (a *App) deckPlan(w http.ResponseWriter, r *http.Request) {
	list, err := a.Store.Decks()
	if err != nil {
		reply(w, nil, err)
		return
	}
	owned, err := a.Store.OwnedByName()
	if err != nil {
		reply(w, nil, err)
		return
	}
	catalogCards, err := a.Store.CatalogByName()
	if err != nil {
		reply(w, nil, err)
		return
	}
	for key, card := range catalogCards {
		cur := owned[key]
		if cur.Price == 0 {
			cur.Price = card.Price
		}
		if cur.Image == "" {
			cur.Image = card.Image
			cur.ID = card.ID
		}
		owned[key] = cur
	}
	plan := decks.Recommend(list, owned, time.Now())
	if t := a.Store.DecksUpdated(); !t.IsZero() {
		plan.Updated = t.Format(time.RFC3339)
	}
	reply(w, plan, nil)
}

func (a *App) deckExport(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
		Text string `json:"text"`
		PNG  string `json:"png"`
	}
	if err := decode(r, &req); err != nil {
		reply(w, nil, err)
		return
	}
	slug := strings.Trim(unsafeName.ReplaceAllString(strings.ToLower(req.Name), "_"), "_")
	if slug == "" {
		slug = "deck"
	}
	var path, body string
	if req.PNG != "" {
		raw, err := decodePNG(req.PNG)
		if err != nil {
			reply(w, nil, err)
			return
		}
		path = filepath.Join(a.Dir, "deck_"+slug+".png")
		if err := os.WriteFile(path, raw, 0o644); err != nil {
			reply(w, nil, err)
			return
		}
	} else {
		path = filepath.Join(a.Dir, "want_"+slug+".txt")
		body = req.Text
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			reply(w, nil, err)
			return
		}
	}
	copied := false
	if a.Clipboard != nil {
		if req.PNG == "" {
			copied = a.Clipboard(body) == nil
		} else {
			copied = a.Clipboard(path) == nil
		}
	}
	reply(w, map[string]any{"path": path, "copied": copied, "text": body}, nil)
}

func decodePNG(data string) ([]byte, error) {
	if i := strings.Index(data, ","); i >= 0 {
		data = data[i+1:]
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return nil, err
	}
	if len(raw) < 8 || string(raw[:8]) != "\x89PNG\r\n\x1a\n" {
		return nil, errors.New("deck image was not a PNG")
	}
	return raw, nil
}
