package scan

import (
	"errors"
	"testing"

	"github.com/nxxhx/telehunting-go/core/models"
)

func TestParse(t *testing.T) {
	rows := []struct {
		in   string
		kind string
		norm string
		id   int64
		peer string
		hash string
		fail bool
	}{
		{in: "https://t.me/canal_a", kind: KindUsername, norm: "canal_a"},
		{in: "t.me/canal_a", kind: KindUsername, norm: "canal_a"},
		{in: "@canal_a", kind: KindUsername, norm: "canal_a"},
		{in: "https://t.me/canal_a?start=1", kind: KindUsername, norm: "canal_a"},
		{in: "https://t.me/joinchat/HASH", kind: KindJoinchat, norm: "https://t.me/joinchat/HASH", hash: "HASH"},
		{in: "t.me/+HASH", fail: true},
		{in: "1234567890", kind: KindID, norm: "1234567890", id: 1234567890, peer: PeerEither},
		{in: "-1001234567890", kind: KindID, norm: "1234567890", id: 1234567890, peer: PeerChannel},
		{in: "-42", kind: KindID, norm: "42", id: 42, peer: PeerChat},
		{in: "https://t.me/c/1234567890/10", kind: KindID, norm: "1234567890", id: 1234567890, peer: PeerChannel},
		{in: "??", fail: true},
	}

	for _, row := range rows {
		got, err := Parse(row.in)
		if row.fail {
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("Parse(%q) err = %v", row.in, err)
			}
			if got != (Seed{}) {
				t.Fatalf("Parse(%q) = %+v", row.in, got)
			}
			continue
		}
		if err != nil {
			t.Fatalf("Parse(%q) err = %v", row.in, err)
		}
		want := Seed{
			Input:      row.in,
			Kind:       row.kind,
			Normalized: row.norm,
			ID:         row.id,
			Peer:       row.peer,
			Hash:       row.hash,
		}
		if got != want {
			t.Fatalf("Parse(%q) = %+v, want %+v", row.in, got, want)
		}
	}

	if got := CleanLink("https://t.me/canal"); got != "canal" {
		t.Fatalf("CleanLink canal = %q", got)
	}
	if got := CleanLink("https://t.me/joinchat/HASH"); got != "https://t.me/joinchat/HASH" {
		t.Fatalf("CleanLink joinchat = %q", got)
	}
	if got := CleanLink("t.me/+HASH"); got != "" {
		t.Fatalf("CleanLink plus = %q", got)
	}
	if got := CleanLink("t.me/canal?start=1"); got != "canal" {
		t.Fatalf("CleanLink query = %q", got)
	}
	if got := CleanLink("t.me/s/canal"); got != "s" {
		t.Fatalf("CleanLink preview = %q", got)
	}
	if got := CleanLink("sem match"); got != "" {
		t.Fatalf("CleanLink vazio = %q", got)
	}
	for _, sample := range []string{"canal", "https://t.me/joinchat/HASH", "sem match"} {
		if got, want := CleanLink(sample), models.CleanLink(sample); got != want {
			t.Fatalf("CleanLink(%q) = %q, models = %q", sample, got, want)
		}
	}
}
