package model

// MessageMeta identifica a mensagem lida e o chat de onde ela veio.
// ID é o id da mensagem no Telegram. Source é o nome de exibição desse chat.
type MessageMeta struct {
	ID     int
	Source string
}

// Message é o texto capturado, antes do filtro de aceitação.
type Message struct {
	Meta MessageMeta
	Text string
}
