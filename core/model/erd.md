# raw_messages

Uma linha é uma mensagem do Telegram. `constructor` diz se o objeto é `message`, `messageService` ou `messageEmpty`. `raw` guarda o JSON do objeto. O caminho do scan fica nas colunas `seed_*`, `entry_*` e `path`.

A chave única é `(peer_type, peer_id, message_id)`, com o nome `uidx_raw_message`. `peer_type` vazio e `peer_id` 0 entram na chave quando a mensagem não tem peer. Há índice em `scan_id` (`idx_raw_messages_scan_id`) e em `seed_normalized` (`idx_raw_messages_seed_normalized`).

`peer_type` e `from_type` usam `user`, `chat` ou `channel`. `media_constructor` e `action_constructor` usam o nome TL do objeto, quando existe. Datas são unix segundos. `text` é o campo TL `message`. `path` é um array JSON de links normalizados, da semente até o chat da mensagem. Na profundidade 0 esse array tem um elemento e `entry_from` fica vazio.

```mermaid
erDiagram
    raw_messages {
        bigint id PK
        text peer_type "not null"
        bigint peer_id "not null"
        int message_id "not null"
        text constructor "not null"
        bigint date
        bigint edit_date
        text from_type
        bigint from_id
        text text
        boolean out "not null default false"
        boolean mentioned "not null default false"
        boolean media_unread "not null default false"
        boolean silent "not null default false"
        boolean post "not null default false"
        boolean from_scheduled "not null default false"
        boolean legacy "not null default false"
        boolean edit_hide "not null default false"
        boolean pinned "not null default false"
        boolean noforwards "not null default false"
        int reply_to_message_id
        text fwd_from_peer_type
        bigint fwd_from_peer_id
        int fwd_from_message_id
        bigint fwd_date
        bigint via_bot_id
        bigint grouped_id
        int views
        int forwards
        text post_author
        text media_constructor
        text action_constructor
        jsonb raw "not null"
        text scan_id "not null"
        bigint scanned_at "not null"
        text seed_input "not null"
        text seed_normalized "not null"
        text entry_input "not null"
        text entry_normalized "not null"
        int entry_depth "not null"
        text entry_from
        jsonb path "not null"
        bigint entry_entity_id
        text entry_entity_type
        text entry_title
        text entry_username
    }
```
