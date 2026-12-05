---
name: integration-adapter
description: Написание адаптеров к внешним сервисам (topmd-middlelayer для 1С, omnichannel_topmd для WhatsApp/Instagram, Binotel/HubTalk) и режима fixtures.
---
# Процедура: Интеграционный адаптер

1. Все внешние клиенты описываются Go-интерфейсами в `backend/internal/adapters/`.
2. Реализуй две версии каждого интерфейса:
   - `fixtures` (активна при `CRM_SOURCE=fixtures`) — работает в памяти на демо-данных без сети.
   - `http` — реальные вызовы по контрактам `topmd-middlelayer` (`/api/site/*` с заголовком `X-Site-Key` и `idempotencyKey`) и `omnichannel_topmd`.
3. При сбое `book` в 1С, если запрос мог дойти до 1С, автоматический ретрай запрещён.
4. Входящие вебхуки обязаны проверять подпись/секрет и дедуплицироваться через Valkey (`SET NX EX 300`).
