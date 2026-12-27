package store

import (
	"path/filepath"
	"testing"
	"time"

	"riftboundbulksorter/internal/catalog"
)

func open(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	c, err := catalog.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SeedCatalog(c); err != nil {
		t.Fatal(err)
	}
	return s, path
}

func TestInventoryAndFolders(t *testing.T) {
	s, path := open(t)
	cleave, err := s.Lookup(MasterID, "0041")
	if err != nil || cleave.Name != "Cleave" {
		t.Fatalf("lookup: %+v %v", cleave, err)
	}
	deck, err := s.CreateFolder("Deck")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateFolder("deck"); err == nil {
		t.Fatal("duplicate folder name accepted")
	}
	must(t, s.Adjust(MasterID, cleave.ID, 1))
	must(t, s.Adjust(deck, cleave.ID, 1))
	must(t, s.Adjust(deck, cleave.ID, 1))

	c, _ := s.Card(deck, cleave.ID)
	if c.Master != 3 || c.Folder != 2 {
		t.Fatalf("counts = %d/%d", c.Master, c.Folder)
	}
	must(t, s.Adjust(deck, cleave.ID, -1))
	must(t, s.DumpFolder(deck))
	folders, _ := s.Folders()
	if folders[0].Count != 2 || folders[1].Count != 0 {
		t.Fatalf("after dump: %+v", folders)
	}

	must(t, s.Adjust(deck, cleave.ID, 1))
	must(t, s.SetCurrent(deck))
	must(t, s.DeleteFolder(deck))
	if s.Current() != MasterID {
		t.Fatal("current folder not reset")
	}
	list, _ := s.List(MasterID)
	if len(list) != 2 || list[0].Quantity != 1 || list[0].Folder != 2 {
		t.Fatalf("list: %+v", list)
	}

	s.Close()
	again, err := Open(path)
	must(t, err)
	defer again.Close()
	c, _ = again.Card(MasterID, cleave.ID)
	if c.Master != 2 {
		t.Fatalf("persisted count = %d", c.Master)
	}
}

func TestEntryOrder(t *testing.T) {
	s, _ := open(t)
	for _, id := range []string{"OGN-003", "OGN-004", "OGN-005", "OGN-003"} {
		must(t, s.Adjust(MasterID, id, 1))
	}
	order := func() string {
		list, err := s.List(MasterID)
		must(t, err)
		out := ""
		for _, e := range list {
			out += e.ID + " "
		}
		return out
	}
	if got := order(); got != "OGN-003 OGN-005 OGN-004 OGN-003 " {
		t.Fatalf("order = %q", got)
	}
	list, _ := s.List(MasterID)
	must(t, s.AdjustEntry(list[1].EntryID, 1))
	list, _ = s.List(MasterID)
	if list[1].Quantity != 2 {
		t.Fatalf("quantity = %d", list[1].Quantity)
	}
	must(t, s.AdjustEntry(list[2].EntryID, -1))
	must(t, s.Adjust(MasterID, "OGN-003", -1))
	if got := order(); got != "OGN-005 OGN-003 " {
		t.Fatalf("after removals = %q", got)
	}
}

func TestMigratesInventory(t *testing.T) {
	s, path := open(t)
	_, err := s.db.Exec(`CREATE TABLE inventory (folder_id INTEGER, card_id TEXT, quantity INTEGER);
		INSERT INTO inventory VALUES (1, 'OGN-004', 3);`)
	must(t, err)
	s.Close()
	again, err := Open(path)
	must(t, err)
	defer again.Close()
	list, err := again.List(MasterID)
	must(t, err)
	if len(list) != 1 || list[0].Quantity != 3 {
		t.Fatalf("migrated: %+v", list)
	}
}

func TestSearchAndRefresh(t *testing.T) {
	s, _ := open(t)
	hits, err := s.Search(MasterID, "pit rookie", 10)
	must(t, err)
	if len(hits) == 0 || hits[0].Name != "Pit Rookie" {
		t.Fatalf("search: %+v", hits)
	}
	card := hits[0].Card
	must(t, s.Adjust(MasterID, card.ID, 1))
	card.Price = 12.34
	now := time.Now()
	must(t, s.SaveCatalog(catalog.Catalog{Cards: []catalog.Card{card}}, now))
	got, _ := s.Card(MasterID, card.ID)
	if got.Price != 12.34 || got.Master != 1 {
		t.Fatalf("after refresh: %+v", got)
	}
	if s.CatalogUpdated().Unix() != now.Unix() {
		t.Fatal("refresh time not stored")
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
