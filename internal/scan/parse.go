package scan

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

const (
	KindUsername = "username"
	KindJoinchat = "joinchat"
	KindID       = "id"

	PeerChannel = "channel"
	PeerChat    = "chat"
	PeerEither  = "either"
)

// ErrInvalid é o erro de um valor que não é URL, username nem id.
var ErrInvalid = errors.New("semente inválida")

// Seed é um valor de --seed-channel já classificado.
type Seed struct {
	Input      string
	Kind       string
	Normalized string
	ID         int64
	Peer       string
	Hash       string
}

var (
	usernameOnly = regexp.MustCompile(`^[a-zA-Z0-9_]{5,}$`)
	tmeLink      = regexp.MustCompile(`t\.me/(?:joinchat/)?([a-zA-Z0-9_-]+)`)
	botAPIID     = regexp.MustCompile(`^-100([0-9]+)$`)
	negativeID   = regexp.MustCompile(`^-([0-9]+)$`)
	positiveID   = regexp.MustCompile(`^[0-9]+$`)
	privateC     = regexp.MustCompile(`(?i)^(?:https?://)?t\.me/c/([0-9]+)(?:/[0-9]+)?/?$`)
)

// CleanLink aplica a limpeza do plano.
// Username puro volta igual. Joinchat volta a URL completa. Sem match volta vazio.
func CleanLink(s string) string {
	if i := strings.IndexByte(s, ')'); i >= 0 {
		s = s[:i]
	}
	s = strings.TrimSpace(s)
	if usernameOnly.MatchString(s) {
		return s
	}
	m := tmeLink.FindStringSubmatch(s)
	if m == nil {
		return ""
	}
	if strings.Contains(s, "joinchat") {
		return "https://t.me/joinchat/" + m[1]
	}
	return m[1]
}

// Parse classifica um valor de --seed-channel.
// Id numérico e t.me/c/<id> vêm antes de CleanLink.
func Parse(raw string) (Seed, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Seed{}, ErrInvalid
	}
	if id, peer, ok := numericID(raw); ok {
		return Seed{
			Input:      raw,
			Kind:       KindID,
			Normalized: strconv.FormatInt(id, 10),
			ID:         id,
			Peer:       peer,
		}, nil
	}

	body := raw
	if strings.HasPrefix(body, "@") {
		body = strings.TrimPrefix(body, "@")
	}
	cut := body
	if i := strings.IndexAny(cut, "?#"); i >= 0 {
		cut = cut[:i]
	}
	if m := privateC.FindStringSubmatch(cut); m != nil {
		id, err := strconv.ParseInt(m[1], 10, 64)
		if err != nil || id <= 0 {
			return Seed{}, ErrInvalid
		}
		return Seed{
			Input:      raw,
			Kind:       KindID,
			Normalized: strconv.FormatInt(id, 10),
			ID:         id,
			Peer:       PeerChannel,
		}, nil
	}

	norm := CleanLink(body)
	if norm == "" {
		return Seed{}, ErrInvalid
	}
	const prefix = "https://t.me/joinchat/"
	if rest, ok := strings.CutPrefix(norm, prefix); ok {
		if rest == "" || strings.Contains(rest, "/") {
			return Seed{}, ErrInvalid
		}
		return Seed{
			Input:      raw,
			Kind:       KindJoinchat,
			Normalized: prefix + rest,
			Hash:       rest,
		}, nil
	}
	return Seed{
		Input:      raw,
		Kind:       KindUsername,
		Normalized: norm,
	}, nil
}

func numericID(raw string) (int64, string, bool) {
	if m := botAPIID.FindStringSubmatch(raw); m != nil {
		id, err := strconv.ParseInt(m[1], 10, 64)
		if err != nil || id <= 0 {
			return 0, "", false
		}
		return id, PeerChannel, true
	}
	if m := negativeID.FindStringSubmatch(raw); m != nil {
		id, err := strconv.ParseInt(m[1], 10, 64)
		if err != nil || id <= 0 {
			return 0, "", false
		}
		return id, PeerChat, true
	}
	if positiveID.MatchString(raw) {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			return 0, "", false
		}
		return id, PeerEither, true
	}
	return 0, "", false
}
