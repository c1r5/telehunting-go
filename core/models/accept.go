package models

import "strings"

// Accept aplica o filtro de mensagem do scan.
// Texto vazio fica de fora. Keywords vazia aceita o resto.
// Com keywords, o texto precisa conter uma delas, sem diferenciar maiúsculas.
// linksOnly exige um t.me que CleanLink reconheça.
func Accept(raw RawMessage, keywords []string, linksOnly bool) bool {
	if strings.TrimSpace(raw.Text) == "" {
		return false
	}
	if !allows(raw.Text, keywords) {
		return false
	}
	if linksOnly && !hasLink(raw.Text) {
		return false
	}
	return true
}

func allows(text string, keywords []string) bool {
	if len(keywords) == 0 {
		return true
	}
	low := strings.ToLower(text)
	for _, word := range keywords {
		if word != "" && strings.Contains(low, strings.ToLower(word)) {
			return true
		}
	}
	return false
}

func hasLink(text string) bool {
	for _, raw := range linkFind.FindAllString(text, -1) {
		if CleanLink(raw) != "" {
			return true
		}
	}
	return false
}
