// Package decks reads official Riftbound event deck lists and matches them
// against the cards a user owns.
package decks

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

//go:embed decks.json
var embedded []byte

const (
	site    = "https://playriftbound.com"
	sitemap = site + "/en-us/sitemap_loc.xml"
)

// Card is one line of a deck list.
type Card struct {
	Qty  int    `json:"qty"`
	Name string `json:"name"`
}

// Deck is one published list from an event article.
type Deck struct {
	ID           string `json:"id"`
	Event        string `json:"event"`
	EventURL     string `json:"eventUrl"`
	EventDate    string `json:"eventDate"`
	Kind         string `json:"kind"`
	Player       string `json:"player"`
	Legend       string `json:"legend"`
	Champion     string `json:"champion"`
	Place        int    `json:"place"`
	LegendRank   string `json:"legendRank"`
	Section      string `json:"section"`
	Main         []Card `json:"main"`
	Battlefields []Card `json:"battlefields"`
	Runes        []Card `json:"runes"`
	Sideboard    []Card `json:"sideboard"`
}

// All returns every card the list calls for, combining sections.
func (d Deck) All() []Card {
	var out []Card
	add := func(cards []Card) {
		for _, c := range cards {
			out = append(out, c)
		}
	}
	if d.Legend != "" {
		out = append(out, Card{1, d.Legend})
	}
	if d.Champion != "" {
		out = append(out, Card{1, d.Champion})
	}
	add(d.Main)
	add(d.Battlefields)
	add(d.Runes)
	add(d.Sideboard)
	return merge(out)
}

func merge(cards []Card) []Card {
	order := []string{}
	qty := map[string]int{}
	name := map[string]string{}
	for _, c := range cards {
		key := Norm(c.Name)
		if key == "" || c.Qty <= 0 {
			continue
		}
		if _, ok := qty[key]; !ok {
			order = append(order, key)
			name[key] = c.Name
		}
		qty[key] += c.Qty
	}
	out := make([]Card, 0, len(order))
	for _, key := range order {
		out = append(out, Card{qty[key], name[key]})
	}
	return out
}

// Embedded returns the deck snapshot bundled with the executable.
func Embedded() ([]Deck, error) {
	var decks []Deck
	err := json.Unmarshal(embedded, &decks)
	return decks, err
}

// Fetch downloads the current set of official event deck lists.
func Fetch(ctx context.Context, client *http.Client) ([]Deck, error) {
	body, err := get(ctx, client, sitemap)
	if err != nil {
		return nil, err
	}
	var decks []Deck
	for _, url := range articleURLs(string(body)) {
		page, err := get(ctx, client, url)
		if err != nil {
			continue
		}
		decks = append(decks, ParseArticle(url, string(page))...)
	}
	if len(decks) == 0 {
		return nil, fmt.Errorf("no event deck lists were found")
	}
	return decks, nil
}

func get(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "RiftboundBulkSorter/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 8<<20))
}

var locRE = regexp.MustCompile(`<loc>([^<]+)</loc>`)
var articleRE = regexp.MustCompile(`(?i)(best-ofs|best-of|top-decks|best-decks)`)

func articleURLs(sitemapXML string) []string {
	var urls []string
	seen := map[string]bool{}
	for _, m := range locRE.FindAllStringSubmatch(sitemapXML, -1) {
		u := m[1]
		if !strings.Contains(u, "/en-us/news/") || !articleRE.MatchString(u) || seen[u] {
			continue
		}
		seen[u] = true
		urls = append(urls, u)
	}
	sort.Strings(urls)
	return urls
}

var (
	tagRE     = regexp.MustCompile(`(?is)<(script|style).*?</(script|style)>`)
	brRE      = regexp.MustCompile(`(?i)<br\s*/?>`)
	blockRE   = regexp.MustCompile(`(?i)</(p|div|h[1-6]|li|tr|td|th|ul|ol|figure)>`)
	anyTagRE  = regexp.MustCompile(`<[^>]+>`)
	spaceRE   = regexp.MustCompile(`\s+`)
	dateRE    = regexp.MustCompile(`datePublished"\s*:\s*"([^"]+)"`)
	titleRE   = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	sectionRE = regexp.MustCompile(`(?i)^(legend|champion|main deck|battlefields?|rune pool|runes|sideboard)\s*:?\s*(.*)$`)
	qtyRE     = regexp.MustCompile(`^(\d+)\s+(.+)$`)
	rankRE    = regexp.MustCompile(`#\s*(\d+)`)
)

// ParseArticle extracts deck lists from one official news page.
func ParseArticle(url, page string) []Deck {
	lines := textLines(page)
	event := eventName(url, page)
	date := ""
	if m := dateRE.FindStringSubmatch(page); m != nil {
		date = m[1]
		if len(date) >= 10 {
			date = date[:10]
		}
	}
	kind := "Regional Qualifier"
	if strings.Contains(strings.ToLower(url), "championship") {
		kind = "Regional Championship"
	}
	seen := map[string]bool{}
	section := ""
	var decks []Deck
	for i := 0; i < len(lines); i++ {
		low := strings.ToLower(lines[i])
		if strings.Contains(low, "best-of deck") || strings.Contains(low, "best of deck") {
			section = "Best Of"
			continue
		}
		if strings.Contains(low, "top 8 deck") {
			section = "Top 8"
			continue
		}
		if !strings.HasPrefix(low, "legend rank") {
			continue
		}
		player := ""
		if i > 0 {
			player = lines[i-1]
		}
		rankLine := lines[i]
		overall := ""
		if i+1 < len(lines) && strings.HasPrefix(strings.ToLower(lines[i+1]), "overall") {
			overall = lines[i+1]
			i++
		} else if strings.Contains(strings.ToLower(rankLine), "overall") {
			overall = rankLine
		}
		i++
		deck := Deck{
			Event: event, EventURL: url, EventDate: date, Kind: kind,
			Player: player, LegendRank: rankLine, Section: section,
			Place: placeOf(overall),
		}
		current := ""
		for i < len(lines) {
			if strings.HasPrefix(strings.ToLower(lines[i]), "legend rank") {
				i--
				break
			}
			if i+1 < len(lines) && strings.HasPrefix(strings.ToLower(lines[i+1]), "legend rank") {
				break
			}
			lowLine := strings.ToLower(lines[i])
			if lowLine == "related articles" || strings.Contains(lowLine, "top 8 deck") || strings.Contains(lowLine, "best-of deck") || strings.Contains(lowLine, "best of deck") {
				i--
				break
			}
			if m := sectionRE.FindStringSubmatch(lines[i]); m != nil {
				current = sectionName(m[1])
				if rest := strings.TrimSpace(m[2]); rest != "" {
					addLine(&deck, current, rest)
				}
				i++
				continue
			}
			if current != "" {
				addLine(&deck, current, lines[i])
			}
			i++
		}
		if deck.Legend == "" && deck.Champion != "" {
			deck.Legend = strings.TrimSpace(strings.Split(deck.Champion, ",")[0])
		}
		if len(deck.Main) == 0 {
			continue
		}
		key := Norm(deck.Player) + "|" + Norm(deck.Legend)
		if seen[key] {
			continue
		}
		seen[key] = true
		deck.ID = fmt.Sprintf("%s|%d|%s|%d", url, len(decks), deck.Player, deck.Place)
		decks = append(decks, deck)
	}
	return decks
}

func addLine(deck *Deck, section, line string) {
	line = strings.TrimSpace(line)
	if line == "" || strings.EqualFold(line, "x") {
		return
	}
	qty, name := 1, line
	if m := qtyRE.FindStringSubmatch(line); m != nil {
		qty, _ = strconv.Atoi(m[1])
		name = strings.TrimSpace(m[2])
	}
	name = strings.Trim(name, " :")
	if name == "" {
		return
	}
	card := Card{qty, name}
	switch section {
	case "legend":
		deck.Legend = name
	case "champion":
		deck.Champion = name
	case "main":
		deck.Main = append(deck.Main, card)
	case "battlefields":
		deck.Battlefields = append(deck.Battlefields, card)
	case "runes":
		deck.Runes = append(deck.Runes, card)
	case "sideboard":
		deck.Sideboard = append(deck.Sideboard, card)
	}
}

func sectionName(s string) string {
	s = strings.ToLower(s)
	switch {
	case strings.HasPrefix(s, "battlefield"):
		return "battlefields"
	case strings.HasPrefix(s, "rune"):
		return "runes"
	case strings.HasPrefix(s, "main"):
		return "main"
	default:
		return s
	}
}

func placeOf(line string) int {
	all := rankRE.FindAllStringSubmatch(line, -1)
	if len(all) == 0 {
		return 0
	}
	n, _ := strconv.Atoi(all[len(all)-1][1])
	return n
}

func eventName(url, page string) string {
	if m := titleRE.FindStringSubmatch(page); m != nil {
		title := strings.TrimSpace(html.UnescapeString(anyTagRE.ReplaceAllString(m[1], "")))
		title = strings.TrimSuffix(title, " | Riftbound")
		if title != "" && !strings.EqualFold(title, "Riftbound") {
			return title
		}
	}
	slug := strings.Trim(url, "/")
	if i := strings.LastIndex(slug, "/"); i >= 0 {
		slug = slug[i+1:]
	}
	return strings.ReplaceAll(slug, "-", " ")
}

func textLines(page string) []string {
	page = tagRE.ReplaceAllString(page, " ")
	page = brRE.ReplaceAllString(page, "\n")
	page = blockRE.ReplaceAllString(page, "\n")
	page = anyTagRE.ReplaceAllString(page, "")
	page = html.UnescapeString(page)
	page = strings.ReplaceAll(page, "\u00a0", " ")
	var lines []string
	for _, line := range strings.Split(page, "\n") {
		line = strings.TrimSpace(spaceRE.ReplaceAllString(line, " "))
		if line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

var nonAlnum = regexp.MustCompile(`[^a-z0-9]+`)

// Norm folds a card name so deck lists and the catalog can be compared.
func Norm(name string) string {
	n := strings.ToLower(name)
	n = strings.ReplaceAll(n, "’", "'")
	n = strings.ReplaceAll(n, "‘", "'")
	n = strings.ReplaceAll(n, "'", "")
	n = strings.ReplaceAll(n, " - starter", "")
	n = strings.TrimSuffix(n, " starter")
	n = strings.ReplaceAll(n, " - ", " ")
	n = strings.ReplaceAll(n, ",", " ")
	n = strings.ReplaceAll(n, " the ", " ")
	n = nonAlnum.ReplaceAllString(n, " ")
	return strings.Join(strings.Fields(n), " ")
}

// AgeDays returns how old an event date is.
func AgeDays(date string, now time.Time) float64 {
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return 365
	}
	d := now.Sub(t).Hours() / 24
	if d < 0 {
		return 0
	}
	return d
}
