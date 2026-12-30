// Package catalog loads Riftbound card data and prices from riftbound.gg and
// defines how typed card codes map to cards.
package catalog

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

//go:embed cards.json
var embedded []byte

// DefaultSource is the API that backs https://riftbound.gg/prices/.
const DefaultSource = "https://api.dotgg.gg"

// Set is a Riftbound expansion. Number is the release order used as the last
// digit of a card code.
type Set struct {
	Number int    `json:"number"`
	Code   string `json:"code"`
	Name   string `json:"name"`
}

// Card is one printing of a card.
type Card struct {
	ID        string  `json:"id"`
	Set       int     `json:"set"`
	Name      string  `json:"name"`
	Number    string  `json:"number"`    // e.g. "110/219"
	Collector string  `json:"collector"` // e.g. "110"
	Code      string  `json:"code"`      // normalized lookup key
	Variant   string  `json:"variant,omitempty"`
	Rarity    string  `json:"rarity,omitempty"`
	Type      string  `json:"type,omitempty"`
	Image     string  `json:"image,omitempty"`
	Price     float64 `json:"price,omitempty"`
	FoilPrice float64 `json:"foilPrice,omitempty"`
}

// Catalog is a snapshot of the sets and cards.
type Catalog struct {
	Sets  []Set  `json:"sets"`
	Cards []Card `json:"cards"`
}

// Embedded returns the snapshot bundled with the executable.
func Embedded() (Catalog, error) {
	var c Catalog
	err := json.Unmarshal(embedded, &c)
	return c, err
}

// knownSets pins the set numbers so they never shift.
var knownSets = []Set{
	{1, "OGN", "Origins"},
	{2, "SFD", "Spiritforged"},
	{3, "UNL", "Unleashed"},
	{4, "VEN", "Vendetta"},
	{5, "RAD", "Radiance"},
	{6, "LGC", "Legacy"},
	{7, "REC", "The Reckoning"},
	{8, "OGS", "Proving Grounds"},
}

// Fetch downloads the current sets, cards and prices.
func Fetch(ctx context.Context, client *http.Client, base string) (Catalog, error) {
	stamp := strconv.FormatInt(time.Now().Unix()/3600, 10)
	sets, err := get(ctx, client, base+"/cgfw/getsets?game=riftbound&cache="+stamp)
	if err != nil {
		return Catalog{}, err
	}
	cards, err := get(ctx, client, base+"/cgfw/getcards?game=riftbound&mode=indexed&cache="+stamp)
	if err != nil {
		return Catalog{}, err
	}
	return Parse(sets, cards)
}

func get(ctx context.Context, client *http.Client, u string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "RiftboundBulkSorter/1.0")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("riftbound.gg returned %s", resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 64<<20))
}

type rawSet struct {
	Code        string `json:"code"`
	Name        string `json:"name"`
	ReleaseDate any    `json:"ReleaseDate"`
}

var idPattern = regexp.MustCompile(`^([A-Z0-9]+)-([A-Za-z]*\d+[A-Za-z]*)(-STAR)?$`)

// Parse converts the riftbound.gg set and indexed card responses.
func Parse(setsJSON, cardsJSON []byte) (Catalog, error) {
	var rawSets []rawSet
	if err := json.Unmarshal(setsJSON, &rawSets); err != nil {
		return Catalog{}, fmt.Errorf("reading sets: %w", err)
	}
	var raw struct {
		Names []string `json:"names"`
		Data  [][]any  `json:"data"`
	}
	if err := json.Unmarshal(cardsJSON, &raw); err != nil {
		return Catalog{}, fmt.Errorf("reading cards: %w", err)
	}
	col := map[string]int{}
	for i, n := range raw.Names {
		col[n] = i
	}
	for _, need := range []string{"id", "name", "image", "price"} {
		if _, ok := col[need]; !ok {
			return Catalog{}, fmt.Errorf("card data is missing %q", need)
		}
	}

	byCode := map[string]Set{}
	for _, s := range knownSets {
		byCode[s.Code] = s
	}
	sort.SliceStable(rawSets, func(i, j int) bool {
		return number(rawSets[i].ReleaseDate) < number(rawSets[j].ReleaseDate)
	})
	next := len(knownSets) + 1
	for _, rs := range rawSets {
		code := strings.ToUpper(rs.Code)
		if _, ok := byCode[code]; ok || code == "" || next > 9 {
			continue
		}
		byCode[code] = Set{next, code, rs.Name}
		next++
	}

	var cards []Card
	seen := map[string]bool{}
	setSize := map[int]int{}
	spoilers := map[int]int{}
	totals := map[int]int{}
	for _, row := range raw.Data {
		field := func(name string) any {
			i, ok := col[name]
			if !ok || i >= len(row) {
				return nil
			}
			return row[i]
		}
		id := text(field("id"))
		m := idPattern.FindStringSubmatch(id)
		if m == nil || number(field("promo")) != 0 {
			continue
		}
		set, ok := byCode[m[1]]
		if !ok {
			continue
		}
		parts := codePart.FindStringSubmatch(strings.ToUpper(m[2]))
		if parts == nil {
			continue
		}
		collector := parts[1] + parts[2] + strings.ToLower(parts[3])
		variant := ""
		if m[3] != "" {
			collector += "*"
			variant = "Signature"
		} else if parts[1] == "" && parts[3] != "" {
			variant = "Alternate Art"
		} else if parts[1] == "SP" {
			variant = "Special Art"
		} else if parts[1] == "R" && parts[3] != "" {
			variant = "Alternate Art"
		}
		code := NormalizeCode(collector)
		key := fmt.Sprintf("%d/%s", set.Number, code)
		if code == "" || seen[key] {
			continue
		}
		seen[key] = true

		rarity := text(field("rarity"))
		if parts[1] == "" && parts[3] == "" && m[3] == "" && rarity != "Showcase" {
			n, _ := strconv.Atoi(parts[2])
			if n > setSize[set.Number] {
				setSize[set.Number] = n
			}
		}
		totals[set.Number]++
		if number(field("spoiler")) != 0 {
			spoilers[set.Number]++
		}
		image := text(field("image"))
		if !AllowedImage(image) {
			image = ""
		}
		cards = append(cards, Card{
			ID:        id,
			Set:       set.Number,
			Name:      strings.TrimSpace(text(field("name"))),
			Collector: collector,
			Code:      code,
			Variant:   variant,
			Rarity:    rarity,
			Type:      text(field("type")),
			Image:     image,
			Price:     number(field("price")),
			FoilPrice: number(field("foilPrice")),
		})
	}
	if len(cards) == 0 {
		return Catalog{}, fmt.Errorf("riftbound.gg returned no cards")
	}

	used := map[int]bool{}
	for i := range cards {
		c := &cards[i]
		used[c.Set] = true
		c.Number = c.Collector
		size := setSize[c.Set]
		if c.Collector[0] >= '0' && c.Collector[0] <= '9' && size > 0 && spoilers[c.Set]*2 < totals[c.Set] {
			c.Number = fmt.Sprintf("%s/%03d", c.Collector, size)
			n, _ := strconv.Atoi(codePart.FindStringSubmatch(c.Code)[2])
			if n > size && c.Variant == "" {
				c.Variant = "Overnumbered"
			}
		}
	}
	SortCards(cards)

	var sets []Set
	for _, s := range byCode {
		if used[s.Number] {
			sets = append(sets, s)
		}
	}
	sort.Slice(sets, func(i, j int) bool { return sets[i].Number < sets[j].Number })
	return Catalog{Sets: sets, Cards: cards}, nil
}

// AllowedImage reports whether u points at riftbound.gg's image host.
func AllowedImage(u string) bool {
	p, err := url.Parse(u)
	return err == nil && p.Scheme == "https" && p.Host == "static.dotgg.gg"
}

func text(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case []any:
		var out []string
		for _, e := range t {
			if s := text(e); s != "" {
				out = append(out, s)
			}
		}
		return strings.Join(out, ", ")
	}
	return ""
}

func number(v any) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case string:
		f, _ := strconv.ParseFloat(t, 64)
		return f
	case bool:
		if t {
			return 1
		}
	}
	return 0
}

var codePart = regexp.MustCompile(`^([A-Z]*)(\d+)([A-Z*]*)$`)

// NormalizeCode turns a collector number such as "138a" or "SP3" into a
// canonical lookup key.
func NormalizeCode(s string) string {
	m := codePart.FindStringSubmatch(strings.ToUpper(strings.TrimSpace(s)))
	if m == nil {
		return ""
	}
	n, err := strconv.Atoi(m[2])
	if err != nil {
		return ""
	}
	if m[1] == "" {
		return fmt.Sprintf("%03d%s", n, m[3])
	}
	return fmt.Sprintf("%s%d%s", m[1], n, m[3])
}

// ParseInput splits a typed code such as "1103" into its normalized card key
// and set number. The last digit is always the set number.
func ParseInput(input string) (code string, set int, ok bool) {
	input = strings.ToUpper(strings.TrimSpace(input))
	if len(input) < 4 || len(input) > 7 {
		return "", 0, false
	}
	last := input[len(input)-1]
	if last < '1' || last > '9' {
		return "", 0, false
	}
	code = NormalizeCode(input[:len(input)-1])
	if code == "" {
		return "", 0, false
	}
	return code, int(last - '0'), true
}

// SortCards orders cards by set and collector number.
func SortCards(cards []Card) {
	sort.SliceStable(cards, func(i, j int) bool {
		a, b := cards[i], cards[j]
		if a.Set != b.Set {
			return a.Set < b.Set
		}
		return SortKey(a.Code) < SortKey(b.Code)
	})
}

// SortKey puts numbered cards before prefixed ones such as runes and tokens.
func SortKey(code string) string {
	m := codePart.FindStringSubmatch(code)
	if m == nil {
		return "2" + code
	}
	n, _ := strconv.Atoi(m[2])
	if m[1] == "" {
		return fmt.Sprintf("0%05d%s", n, m[3])
	}
	return fmt.Sprintf("1%s%05d%s", m[1], n, m[3])
}
