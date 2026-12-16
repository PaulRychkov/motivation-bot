# telegram-service

Bridge between the Telegram Bot API and Kafka, built on `github.com/go-telegram/bot` (long polling). It has no database and no HTTP port.

## Flows

- **Incoming**: text messages, photos and button presses → `bot.tg-updates` `{update_id, chat_id, message_id, text, username, date, …}`; the partition key is chat_id.
- **Outgoing**: consumer of `bot.tg-outgoing` `{correlation_id, chat_id, text, reply_to_message_id?, …}` → sendMessage or an edit of a message that is already there. When a reply cannot be attached, the message goes out without it.
- **Reactions**: an outgoing with `react_to` (a telegram message id) and `reaction` (one emoji; empty clears it) sets a reaction with setMessageReaction instead of sending a message; failures are only logged at debug level and no confirmation is published.
- **Confirmations**: the result → `bot.tg-sent` `{correlation_id, chat_id, message_id}`; core-service stores telegram_message_id and emits intervention.sent.

## Run

```
go run ./cmd/telegram-service
```

Requires Kafka and `TELEGRAM_BOT_TOKEN` in `.env` (the service stops with an error without it). Consumer group — `bot-telegram-group`.
