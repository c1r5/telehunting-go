package models

import "testing"

func TestRawMessage(t *testing.T) {
	got := RawMessage{
		Meta: MessageMeta{ID: 10, Source: "canal"},
		Text: "https://t.me/exemplo",
	}
	if got.Meta.ID != 10 {
		t.Fatalf("ID = %d", got.Meta.ID)
	}
	if got.Meta.Source != "canal" {
		t.Fatalf("Source = %q", got.Meta.Source)
	}
	if got.Text != "https://t.me/exemplo" {
		t.Fatalf("Text = %q", got.Text)
	}
}
