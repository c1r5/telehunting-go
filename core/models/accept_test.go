package models

import (
	"reflect"
	"testing"
)

func TestAccept(t *testing.T) {
	in := []RawMessage{
		{Meta: MessageMeta{ID: 1, Source: "canal"}, Text: "   "},
		{Meta: MessageMeta{ID: 2, Source: "canal"}, Text: "beta sem link"},
		{Meta: MessageMeta{ID: 3, Source: "canal"}, Text: "alpha solto"},
		{Meta: MessageMeta{ID: 4, Source: "canal"}, Text: "alpha https://t.me/exemplo"},
		{Meta: MessageMeta{ID: 5, Source: "canal"}, Text: "https://t.me/outro"},
	}

	kept := func(keywords []string, linksOnly bool) []RawMessage {
		var out []RawMessage
		for _, raw := range in {
			if Accept(raw, keywords, linksOnly) {
				out = append(out, raw)
			}
		}
		return out
	}

	if got := kept([]string{"alpha"}, true); !reflect.DeepEqual(got, []RawMessage{in[3]}) {
		t.Fatalf("keywords e link = %+v", got)
	}
	if got := kept([]string{}, true); !reflect.DeepEqual(got, []RawMessage{in[3], in[4]}) {
		t.Fatalf("sem keywords = %+v", got)
	}
	if got := kept([]string{"alpha"}, false); !reflect.DeepEqual(got, []RawMessage{in[2], in[3]}) {
		t.Fatalf("sem links_only = %+v", got)
	}
}
