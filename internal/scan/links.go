package scan

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
)

// SourceText é um texto já aceito e o nome de exibição de quem o citou.
type SourceText struct {
	Source string `json:"source"`
	Text   string `json:"text"`
	Parent string `json:"parent,omitempty"`
	Seq    int    `json:"seq,omitempty"`
}

// Link é um t.me distinto, com a soma das menções.
type Link struct {
	Normalized  string   `json:"normalized"`
	URL         string   `json:"url"`
	Kind        string   `json:"kind"`
	Mentions    int      `json:"mentions"`
	Sources     []string `json:"sources"`
	Description string   `json:"description"`
}

var linkFind = regexp.MustCompile(`t\.me/(?:joinchat/)?[a-zA-Z0-9_-]+`)

// CollectLinks extrai, distingue e ordena os links dos textos.
// A ordem é menções decrescentes e, no empate, normalized.
func CollectLinks(items []SourceText) []Link {
	type acc struct {
		link Link
		seen map[string]struct{}
	}
	order := []string{}
	by := map[string]*acc{}

	for _, item := range items {
		for _, raw := range linkFind.FindAllString(item.Text, -1) {
			norm := CleanLink(raw)
			if norm == "" {
				continue
			}
			a := by[norm]
			if a == nil {
				kind := KindUsername
				url := "https://t.me/" + norm
				if strings.HasPrefix(norm, "https://t.me/joinchat/") {
					kind = KindJoinchat
					url = norm
				}
				a = &acc{
					link: Link{
						Normalized: norm,
						URL:        url,
						Kind:       kind,
						Sources:    []string{},
					},
					seen: map[string]struct{}{},
				}
				by[norm] = a
				order = append(order, norm)
			}
			a.link.Mentions++
			if _, ok := a.seen[item.Source]; !ok {
				a.seen[item.Source] = struct{}{}
				a.link.Sources = append(a.link.Sources, item.Source)
			}
		}
	}

	out := make([]Link, 0, len(order))
	for _, norm := range order {
		out = append(out, by[norm].link)
	}
	slices.SortStableFunc(out, func(a, b Link) int {
		if c := cmp.Compare(b.Mentions, a.Mentions); c != 0 {
			return c
		}
		return cmp.Compare(a.Normalized, b.Normalized)
	})
	return out
}
