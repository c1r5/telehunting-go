package scan

import (
	"reflect"
	"testing"
)

func TestLinks(t *testing.T) {
	got := CollectLinks([]SourceText{
		{Source: "Canal A", Text: "veja https://t.me/outro e https://t.me/outro"},
		{Source: "Canal B", Text: "https://t.me/joinchat/HASH e t.me/+HASH"},
	})
	want := []Link{
		{
			Normalized: "outro",
			URL:        "https://t.me/outro",
			Kind:       KindUsername,
			Mentions:   2,
			Sources:    []string{"Canal A"},
		},
		{
			Normalized:  "https://t.me/joinchat/HASH",
			URL:         "https://t.me/joinchat/HASH",
			Kind:        KindJoinchat,
			Mentions:    1,
			Sources:     []string{"Canal B"},
			Description: "",
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("links = %#v", got)
	}
}
