package models

import (
	"regexp"
	"strings"
)

var (
	usernameOnly = regexp.MustCompile(`^[a-zA-Z0-9_]{5,}$`)
	tmeLink      = regexp.MustCompile(`t\.me/(?:joinchat/)?([a-zA-Z0-9_-]+)`)
	linkFind     = regexp.MustCompile(`t\.me/(?:joinchat/)?[a-zA-Z0-9_-]+`)
)

// CleanLink normaliza um trecho de link do Telegram.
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
