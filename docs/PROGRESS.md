# TopMD CRM — Progress Log

> После завершения каждого тикета дописывайте короткую запись сверху: дата, тикет, что сделано и какие файлы затронуты (см. `AGENTS.md`).

## 2026-12-05 — Инициализация агентского каркаса (pre-CRM-1)
- Настроен манифест `AGENTS.md` (с симлинками `CLAUDE.md`, `GEMINI.md`) и 6 скиллов в `.agents/skills/` (симлинк `.claude/skills`).
- Усилены детерминированные сенсоры `scripts/check-tenancy.sh` (поблочная проверка `-- name:` и `JOIN`) и `scripts/check-no-raw-sql.sh` (backticks, `-i`, CTE `WITH`).
- Актуализирован `Makefile` (`.PHONY`), добавлены `.gitignore`, `.geminiignore`, `.claudeignore` и стартовые заготовки `docs/CONTRACTS.md`, `docs/PROGRESS.md`.
