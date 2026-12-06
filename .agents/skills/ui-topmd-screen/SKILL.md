---
name: ui-topmd-screen
description: Верстка и логика экранов TopMD CRM на React + TypeScript + Vite + Tailwind v4 + shadcn/ui по семантическим дизайн-токенам в стиле topmdhealth.com.
---
# Процедура: UI-экран TopMD CRM

1. Прочитай `references/design-tokens.md` перед вёрсткой.
2. Используй только React + TypeScript + Tailwind v4 + локальные UI-примитивы (`src/components/ui/*`). Не тяни тяжёлые сторонние библиотеки и не подключай Google Fonts CDN (инвариант локальности РК — шрифты `Roboto` и `Geist Mono` подключены локально через `@fontsource/*`).
3. **Запрет вбитых hex-цветов в `.tsx` / `.ts`:** все цвета задаются **строго** через семантические токены `@theme` из `frontend/src/index.css` (`bg-primary`, `bg-sidebar`, `bg-page`, `bg-surface`, `bg-surface-subtle`, `text-ink`, `text-body`, `text-muted`, `border-default`, `border-primary/20`, `bg-danger`, `text-danger-strong` и т.д.) либо `var(--color-*)` для динамических стилей этапов/каналов. Перекраска всей CRM должна оставаться правкой одного файла `frontend/src/index.css`.
4. Соблюдай визуальную иерархию и форму стиля `topmdhealth.com`:
   - Левый тёмно-зелёный сайдбар (`bg-sidebar`, активный пункт `bg-sidebar-active`) с бейджами непрочитанных/просроченных (`bg-danger`).
   - Верхняя панель с глобальным поиском (`rounded-full`) и индикатором «Демо-данные» (если `CRM_SOURCE=fixtures`).
   - Правый Drawer (`600px`) для карточки заявки с быстрыми кнопками («Взять в работу», «Записать в 1С», «Не дозвонились»), ИИ-сводкой и таймлайном.
   - Карточки и секции: `rounded-2xl` / `rounded-xl`, `border-primary/20`, мягкая тень `shadow-sm`; кнопки, чипсы и бейджи: `rounded-full`; мелкие заголовки секций/KPI: `text-[11px] font-semibold uppercase tracking-widest text-muted`.
   - Типографика: `Roboto` (`font-sans`) для текста, `Geist Mono` (`font-mono tabular-nums`) для сумм в тенге, кодов заявок (`L-1041`), счётчиков и таймеров/дат.
5. Все суммы форматируй в тенге (`84 500 ₸`), пустые значения как `—`. Проверяй контраст текста не ниже WCAG AA (`>= 4.5:1`).
6. После правок проверь отсутствие вбитых hex-цветов (`grep -rhoE '\[#[0-9a-fA-F]{3,6}\]' --include='*.tsx' frontend/src | wc -l` → `0`) и запусти `cd frontend && npm run check && npm test`.
