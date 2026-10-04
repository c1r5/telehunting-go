package scan

import (
	"cmp"
	"slices"
)

type mention struct {
	url     string
	parents map[string]struct{}
}

func noteMentions(text, parent string, into map[string]*mention) {
	for _, link := range CollectLinks([]SourceText{{Text: text}}) {
		m := into[link.Normalized]
		if m == nil {
			m = &mention{url: link.URL, parents: map[string]struct{}{}}
			into[link.Normalized] = m
		}
		if parent != "" {
			m.parents[parent] = struct{}{}
		}
	}
}

type follow struct {
	raw  string
	from string
	norm string
}

func followUps(mentions map[string]*mention, seen map[string]struct{}) []follow {
	out := make([]follow, 0, len(mentions))
	for norm, m := range mentions {
		if _, ok := seen[norm]; ok {
			continue
		}
		out = append(out, follow{raw: m.url, from: minParent(m.parents), norm: norm})
	}
	slices.SortFunc(out, func(a, b follow) int {
		if c := cmp.Compare(a.from, b.from); c != 0 {
			return c
		}
		return cmp.Compare(a.norm, b.norm)
	})
	return out
}

func minParent(parents map[string]struct{}) string {
	from := ""
	for parent := range parents {
		if from == "" || parent < from {
			from = parent
		}
	}
	return from
}

func copyScannedDescriptions(links []Link, entries []Entry) {
	about := map[string]string{}
	for _, entry := range entries {
		if entry.Normalized == "" || entry.Entity == nil {
			continue
		}
		about[entry.Normalized] = entry.Entity.Description
	}
	for i := range links {
		if links[i].Kind != KindUsername {
			continue
		}
		if description, ok := about[links[i].Normalized]; ok {
			links[i].Description = description
		}
	}
}

func sortEntries(entries []Entry) {
	slices.SortStableFunc(entries, func(a, b Entry) int {
		if c := cmp.Compare(a.Depth, b.Depth); c != 0 {
			return c
		}
		return cmp.Compare(a.Normalized, b.Normalized)
	})
}
