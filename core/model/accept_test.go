package model

import (
	"reflect"
	"testing"
)

func TestAccept(t *testing.T) {
	in := []Message{
		{Meta: MessageMeta{ID: 1, Source: "canal"}, Text: "   "},
		{Meta: MessageMeta{ID: 2, Source: "canal"}, Text: "beta sem link"},
		{Meta: MessageMeta{ID: 3, Source: "canal"}, Text: "alpha solto"},
		{Meta: MessageMeta{ID: 4, Source: "canal"}, Text: "alpha https://t.me/exemplo"},
		{Meta: MessageMeta{ID: 5, Source: "canal"}, Text: "https://t.me/outro"},
	}

	kept := func(keywords []string) []Message {
		var out []Message
		for _, raw := range in {
			if Accept(raw, keywords) {
				out = append(out, raw)
			}
		}
		return out
	}

	if got := kept([]string{"alpha"}); !reflect.DeepEqual(got, []Message{in[2], in[3]}) {
		t.Fatalf("keywords = %+v", got)
	}
	if got := kept([]string{}); !reflect.DeepEqual(got, []Message{in[1], in[2], in[3], in[4]}) {
		t.Fatalf("sem keywords = %+v", got)
	}
}
