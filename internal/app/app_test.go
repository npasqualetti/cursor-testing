package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"riftboundbulksorter/internal/catalog"
	"riftboundbulksorter/internal/store"
)

func TestExportAndRefresh(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	c, _ := catalog.Embedded()
	if err := st.SeedCatalog(c); err != nil {
		t.Fatal(err)
	}
	a := New(st, dir, fstest.MapFS{"index.html": {Data: []byte("ok")}})
	var clip string
	a.Clipboard = func(s string) error { clip = s; return nil }
	h := a.Handler()

	do := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, a.Path()+path, strings.NewReader(body)))
		return rec
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/state", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("request without token: %d", rec.Code)
	}
	if rec := do("GET", "", ""); rec.Code != 200 {
		t.Fatalf("index: %d", rec.Code)
	}

	for i := 0; i < 2; i++ {
		if rec := do("POST", "api/adjust", `{"id":"OGN-004","delta":1}`); rec.Code != 200 {
			t.Fatalf("adjust: %s", rec.Body)
		}
	}
	rec = do("POST", "api/list", `{}`)
	var res struct {
		Path   string
		Copied bool
	}
	json.Unmarshal(rec.Body.Bytes(), &res)
	data, _ := os.ReadFile(res.Path)
	if string(data) != "1 Cleave [OGN] 004\r\n1 Cleave [OGN] 004\r\n" || !res.Copied || clip != res.Path {
		t.Fatalf("export %q copied=%v", data, res.Copied)
	}
	list, _ := st.List(store.MasterID)
	body := fmt.Sprintf(`{"folder":1,"entry":%d,"delta":1}`, list[0].EntryID)
	if rec := do("POST", "api/entry", body); rec.Code != 200 {
		t.Fatalf("entry: %s", rec.Body)
	}
	data, _ = os.ReadFile(res.Path)
	if string(data) != "2 Cleave [OGN] 004\r\n1 Cleave [OGN] 004\r\n" {
		t.Fatalf("updated export %q", data)
	}
	body = fmt.Sprintf(`{"folder":1,"entry":%d,"delta":-1}`, list[0].EntryID)
	do("POST", "api/entry", body)

	src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "getsets") {
			w.Write([]byte(`[{"code":"OGN","name":"Origins"}]`))
			return
		}
		w.Write([]byte(`{"names":["id","name","image","price","rarity"],"data":[["OGN-004","Cleave","","1.25","Common"]]}`))
	}))
	defer src.Close()
	a.Source = src.URL
	if err := a.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	card, _ := st.Card(store.MasterID, "OGN-004")
	if card.Price != 1.25 || card.Master != 2 {
		t.Fatalf("after refresh: %+v", card)
	}
}
