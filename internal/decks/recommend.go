package decks

import (
	"math"
	"sort"
	"time"
)

// Owned is how many copies of a card name the user has, across printings.
type Owned struct {
	Qty   int
	Price float64
	Image string
	ID    string
}

// Need is one card a deck still requires.
type Need struct {
	Name    string  `json:"name"`
	Qty     int     `json:"qty"`
	Have    int     `json:"have"`
	Missing int     `json:"missing"`
	Price   float64 `json:"price"`
	Image   string  `json:"image,omitempty"`
	ID      string  `json:"id,omitempty"`
}

// Advice is one deck scored against the current inventory.
type Advice struct {
	Deck
	Score      float64 `json:"score"`
	Popularity float64 `json:"popularity"`
	Missing    int     `json:"missing"`
	Needed     int     `json:"needed"`
	Complete   bool    `json:"complete"`
	CanBuild   int     `json:"canBuild"`
	BuildCost  float64 `json:"buildCost"`
	Cards      []Need  `json:"cards"`
}

// Plan is the recommended build order for the current inventory.
type Plan struct {
	Decks     []Advice `json:"decks"`
	Updated   string   `json:"updated,omitempty"`
	Inventory int      `json:"inventory"`
}

// Recommend ranks decks by recent results and how close the inventory is.
// Popular legends from recent events are ranked first, and CanBuild is how
// many copies can be assembled after higher-ranked decks take their cards.
func Recommend(list []Deck, owned map[string]Owned, now time.Time) Plan {
	pop := popularity(list, now)
	advice := make([]Advice, 0, len(list))
	inventory := 0
	for _, o := range owned {
		inventory += o.Qty
	}
	for _, d := range list {
		a := Advice{Deck: d, Popularity: pop[Norm(d.Legend)]}
		a.Score = score(d, a.Popularity, now)
		need := d.All()
		a.Needed = 0
		for _, c := range need {
			have := owned[Norm(c.Name)]
			missing := c.Qty - have.Qty
			if missing < 0 {
				missing = 0
			}
			a.Needed += c.Qty
			a.Missing += missing
			a.BuildCost += float64(missing) * have.Price
			a.Cards = append(a.Cards, Need{
				Name: c.Name, Qty: c.Qty, Have: min(have.Qty, c.Qty), Missing: missing,
				Price: have.Price, Image: have.Image, ID: have.ID,
			})
		}
		a.Complete = a.Missing == 0 && a.Needed > 0
		advice = append(advice, a)
	}
	sort.SliceStable(advice, func(i, j int) bool {
		if advice[i].Complete != advice[j].Complete {
			return advice[i].Complete
		}
		if advice[i].Score != advice[j].Score {
			return advice[i].Score > advice[j].Score
		}
		return advice[i].Missing < advice[j].Missing
	})

	remaining := map[string]int{}
	for k, o := range owned {
		remaining[k] = o.Qty
	}
	for i := range advice {
		n := 0
		for copiesAvailable(advice[i].Deck, remaining) {
			take(advice[i].Deck, remaining)
			n++
			if n > 20 {
				break
			}
		}
		advice[i].CanBuild = n
	}
	return Plan{Decks: advice, Inventory: inventory}
}

func copiesAvailable(d Deck, remaining map[string]int) bool {
	for _, c := range d.All() {
		if remaining[Norm(c.Name)] < c.Qty {
			return false
		}
	}
	return len(d.All()) > 0
}

func take(d Deck, remaining map[string]int) {
	for _, c := range d.All() {
		remaining[Norm(c.Name)] -= c.Qty
	}
}

func score(d Deck, pop float64, now time.Time) float64 {
	age := AgeDays(d.EventDate, now)
	recency := math.Pow(0.5, age/70)
	place := 0.12
	if d.Place > 0 {
		place = 1 / math.Log2(float64(d.Place)+1)
	}
	kind := 1.0
	if d.Kind == "Regional Championship" {
		kind = 1.35
	}
	section := 1.0
	if d.Section == "Top 8" {
		section = 1.15
	}
	return kind * section * recency * place * (0.45 + 0.55*pop)
}

func popularity(list []Deck, now time.Time) map[string]float64 {
	weight := map[string]float64{}
	var total float64
	for _, d := range list {
		w := math.Pow(0.5, AgeDays(d.EventDate, now)/70)
		if d.Kind == "Regional Championship" {
			w *= 1.35
		}
		if d.Place > 0 && d.Place <= 8 {
			w *= 1.4
		}
		key := Norm(d.Legend)
		if key == "" {
			continue
		}
		weight[key] += w
		total += w
	}
	out := map[string]float64{}
	if total == 0 {
		return out
	}
	for k, w := range weight {
		out[k] = w / total
	}
	// Scale so the most popular legend is 1.
	max := 0.0
	for _, v := range out {
		if v > max {
			max = v
		}
	}
	if max > 0 {
		for k, v := range out {
			out[k] = v / max
		}
	}
	return out
}
