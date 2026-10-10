package model

import "strings"

// Accept aplica o filtro de texto do scan.
// Texto vazio fica de fora. Keywords vazia aceita o resto.
// Com keywords, o texto precisa conter uma delas, sem diferenciar maiúsculas.
func Accept(raw Message, keywords []string) bool {
	if strings.TrimSpace(raw.Text) == "" {
		return false
	}
	return allows(raw.Text, keywords)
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
