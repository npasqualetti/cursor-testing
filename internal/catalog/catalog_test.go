package catalog

import "testing"

func TestParseInput(t *testing.T) {
	cases := []struct {
		in   string
		code string
		set  int
		ok   bool
	}{
		{"0041", "004", 1, true},
		{"1103", "110", 3, true},
		{"SP35", "SP3", 5, true},
		{"sp35", "SP3", 5, true},
		{"138a5", "138A", 5, true},
		{"R012", "R1", 2, true},
		{"299*1", "299*", 1, true},
		{"110", "", 0, false},
		{"1100", "", 0, false},
		{"abcd", "", 0, false},
	}
	for _, c := range cases {
		code, set, ok := ParseInput(c.in)
		if code != c.code || set != c.set || ok != c.ok {
			t.Errorf("ParseInput(%q) = %q, %d, %v", c.in, code, set, ok)
		}
	}
}

func TestEmbeddedCatalog(t *testing.T) {
	c, err := Embedded()
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	for _, card := range c.Cards {
		names[string(rune('0'+card.Set))+card.Code] = card.Name
	}
	want := map[string]string{
		"0041": "Cleave",
		"1361": "Pit Rookie",
		"1044": "Tail-Cloaked Matriarch",
		"0673": "Ruined Rex",
		"1103": "Clash of Giants",
		"0744": "Legion Marauder",
	}
	for in, name := range want {
		code, set, _ := ParseInput(in)
		if got := names[string(rune('0'+set))+code]; got != name {
			t.Errorf("%s = %q, want %q", in, got, name)
		}
	}
}

func TestParse(t *testing.T) {
	sets := `[{"code":"OGN","name":"Origins - Main Set","ReleaseDate":"1"},{"code":"OGS","name":"Proving Grounds","ReleaseDate":"1"},{"code":"NEW","name":"New Set","ReleaseDate":"9"}]`
	cards := `{"names":["id","name","image","price","foilPrice","promo","rarity","type"],"data":[
		["OGN-001","Blazing Scorcher","https://static.dotgg.gg/riftbound/cards/OGN-001.webp","0.100000","0.5","0","Common",["Unit"]],
		["OGN-001a","Blazing Scorcher","https://example.com/x.webp",null,"2","0","Showcase",["Unit"]],
		["OGN-002","Big Card","",null,"9","0","Showcase",["Unit"]],
		["OGN-002-STAR","Big Card","",null,"90","0","Showcase",["Unit"]],
		["OGN-001-P","Blazing Scorcher (Promo)","",null,"1","1","Common",["Unit"]],
		["OGS-001","Annie","",null,null,"0","Common",["Unit"]],
		["NEW-001","Fresh","",null,null,"0","Common",["Unit"]]
	]}`
	c, err := Parse([]byte(sets), []byte(cards))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Cards) != 5 || len(c.Sets) != 2 {
		t.Fatalf("got %d cards and %d sets", len(c.Cards), len(c.Sets))
	}
	first := c.Cards[0]
	if first.Number != "001/001" || first.Price != 0.1 || first.FoilPrice != 0.5 || first.Type != "Unit" {
		t.Errorf("unexpected first card: %+v", first)
	}
	if alt := c.Cards[1]; alt.Variant != "Alternate Art" || alt.Image != "" {
		t.Errorf("unexpected alt card: %+v", alt)
	}
	if over := c.Cards[2]; over.Variant != "Overnumbered" {
		t.Errorf("unexpected overnumbered card: %+v", over)
	}
	if star := c.Cards[3]; star.Code != "002*" || star.Variant != "Signature" {
		t.Errorf("unexpected signature card: %+v", star)
	}
	if last := c.Sets[1]; last.Code != "NEW" || last.Number != 8 {
		t.Errorf("unexpected new set: %+v", last)
	}
}
