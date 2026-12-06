# TopMD CRM Design Tokens (стиль лендинга topmdhealth.com)

Единый источник истины — блок `@theme` в `frontend/src/index.css`.
**Правило:** в `.tsx` и `.ts` файлах нельзя вбивать hex-цвета (`bg-[#...]`, `text-[#...]`). Используй только семантические Tailwind-классы из `@theme` или CSS-переменные `var(--color-*)`.

## Типографика (локально, без CDN)
- Основной текст (`font-sans`): `Roboto, system-ui, -apple-system, BlinkMacSystemFont, sans-serif` (пакет `@fontsource/roboto`, веса 400/500/600/700, base 14px, line-height 1.45).
- Моноширинный (`font-mono tabular-nums`): `Geist Mono, ui-monospace, ...` (пакет `@fontsource/geist-mono`, веса 400/500/600) — для сумм в тенге (`84 500 ₸`), кодов заявок (`L-1041`), ID записей 1С, счётчиков и таймеров/дат.

## Форма и композиция
- Карточки и основные контейнеры: `rounded-2xl border border-primary/20 bg-surface shadow-sm` (вложенные карточки канбана/таймлайна: `rounded-xl border-primary/15`).
- Кнопки, бейджи, фильтры-чипсы, переключатели, поле глобального поиска: `rounded-full`.
- Инпуты, текстовые поля, селекты и пункты навигации сайдбара: `rounded-xl`.
- Мелкие подписи и заголовки секций/KPI/таблиц: `text-[11px] font-semibold uppercase tracking-widest text-muted`.

## Палитра и семантические токены (`@theme`)
- **Бренд и акценты:**
  - `primary` (`#2d5740`) — основной акцент (`bg-primary`, `text-primary`, `border-primary/20`)
  - `primary-hover` / `primary-strong` (`#1f3e34`) — тёмный акцент и hover-состояния
  - `primary-soft` / `primary-subtle` (`#eaf1ed`), `primary-tint` (`#f1f6f3`), `primary-border` (`#c5d9cd`)
  - Декоративные акценты лендинга: `accent-green` (`#4eb878`), `accent-mint` (`#7ec8a0`), `accent-gold` (`#d9a441`) — использовать для точек, индикаторов, рамок и акцентов на тёмном сайдбаре (не как мелкий текст на белом фоне)
- **Сайдбар:**
  - `sidebar` (`#1f3e34`), `sidebar-text` (`#d5e4dc`), `sidebar-active` (`#2d5740`), `sidebar-active-text` (`#ffffff`)
- **Поверхности и тёплые границы:**
  - `page` (`#f6f8f7`), `surface` (`#ffffff`), `surface-subtle` / `surface-muted` (`#eaf1ed`), `surface-column` (`#eef3f0`)
  - `default` (`#d8d2c4`, warm neutral), `line-strong` (`#c8c0af`), `control` (`#b9b09e`), `divider` (`#e5e1d7`)
- **Текст (WCAG AA+ >= 4.5:1):**
  - `ink` (`#17261f`), `body` (`#34473e`), `muted` (`#56695f`), `subtle` (`#61736a`)
- **Статусы:**
  - Успех: `success` (`#2d5740`), `success-hover` (`#1f3e34`), `success-strong` (`#1f5339`), `success-bg` (`#e3f2e9`), `success-subtle` (`#eaf1ed`), `success-border` (`#b7d6c3`)
  - Предупреждение (золото): `warning` (`#8c6114`), `warning-strong` / `warning-ink` (`#765010`), `warning-bg` (`#fbf2db`), `warning-subtle` / `warning-tint` (`#fdf7e7`), `warning-border` (`#e6ce96`)
  - Ошибка / просрочка / бейджи (кирпичный): `danger` (`#8f3b2e`), `danger-strong` (`#732d22`), `danger-bg` / `danger-subtle` (`#f9ebe8`), `danger-tint` (`#fbf0ee`), `danger-hover` (`#f3dcd7`), `danger-border` (`#e2bdb6`), `danger-border-strong` (`#dbb0a8`)
  - Внутренний контур (`scope = internal`): `internal-bg` (`#f1edf7`), `internal-fg` (`#594478`)

## Этапы канбана (`STAGES`, `var(--color-stage-*)`, WCAG AA >= 4.5:1)
- `new` (Новая): `#2c6b74` / soft `#e6f2f3`
- `work` (В работе): `#8c6114` / soft `#fbf3df`
- `cb` (Перезвонить): `#665285` / soft `#f1edf7`
- `done` (Записан): `#2d5740` / soft `#e6f2eb`
- `nocall` (Не дозвонились): `#586860` / soft `#ecf0ee`
- `ref` (Отказ): `#8f3b2e` / soft `#f9ebe8`

## Каналы (`CHANNELS`, `var(--color-ch-*)`, WCAG AA >= 7:1)
- `voice` (Голос): bg `#e4f0f2`, fg `#215560`
- `wa` (WhatsApp): bg `#e3f2e9`, fg `#1f5339`
- `ig` (Instagram): bg `#f7e8ef`, fg `#7e3352`

## Статусы проектов (`PROJECT_STATES`, `var(--color-proj-*)`)
- `prod` (Прод): bg `#e3f2e9`, fg `#1f5339`
- `test` (Тест): bg `#fbf2db`, fg `#765010`
- `pilot` (Пилот): bg `#e4f0f2`, fg `#215560`
- `dev` (Разработка): bg `#eaf1ed`, fg `#34473e`

## Статусы диалогов (`DIALOG_STATES`, `var(--color-dlg-*)`)
- `need_operator`: bg `#f9ebe8`, fg `#8f3b2e`, border `#dbb0a8`
- `night_callback`: bg `#fbf0ee`, fg `#8f3b2e`, border `#e2bdb6`
- `bot`: bg `#eaf1ed`, fg `#2d5740`, border `#c5d9cd`
- `closed_by_bot`: bg `#e3f2e9`, fg `#1f5339`, border `#b7d6c3`
- `closed`: bg `#ecf0ee`, fg `#56695f`, border `#d8d2c4`
