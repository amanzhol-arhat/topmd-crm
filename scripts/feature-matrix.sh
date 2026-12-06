#!/usr/bin/env bash
# Карта функционала: что умеет API (router.go) → что вызывает фронтенд (api.ts и др.) → что реально есть в интерфейсе.
# Справочный отчёт для скилла `feature-gap-audit`. Это не сенсор: ничего не валит и всегда завершается с кодом 0.
#
# Использование:  ./scripts/feature-matrix.sh            # markdown в stdout
#                 ./scripts/feature-matrix.sh > out.md
#
# Ограничения (это эвристика на grep/awk, а не компилятор):
#   - роуты читаются только из backend/internal/http/router.go (chi: Get/Post/Patch/Put/Delete, Route, Group, RequireRoles);
#   - URL фронтенда ищутся как строковые литералы "/api/..." в frontend/src (без тестов);
#   - «есть в интерфейсе» = функция из api.ts вызывается хотя бы в одном не-тестовом файле, кроме самого api.ts.
#     Это не гарантирует, что кнопка видна нужной роли, поэтому дальше идёт ручная/агентская проверка.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
ROUTER="$ROOT/backend/internal/http/router.go"
API="$ROOT/frontend/src/lib/api.ts"
SRC="$ROOT/frontend/src"

for f in "$ROUTER" "$API"; do
  if [ ! -f "$f" ]; then
    echo "[feature-matrix] не найден $f — пропускаю." >&2
    exit 0
  fi
done

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

# ---------- 1. Роуты бэкенда: METHOD \t path \t roles \t handler ----------
awk '
function cnt(s, ch,   n, i) { n = 0; for (i = 1; i <= length(s); i++) if (substr(s, i, 1) == ch) n++; return n }
function short(r) {
  if (r == "ClinicOperator") return "operator"
  if (r == "ClinicAdmin") return "admin"
  if (r == "TopMDTeam") return "team"
  if (r == "TopMDSupport") return "support"
  return r
}
BEGIN { depth = 0; roles[0] = "публичный"; prefix[0] = ""; withr = ""; collecting = 0 }
{
  line = $0
  sub(/^[ \t]*\/\/.*/, "", line)

  if (line ~ /\.Use\(AuthMiddleware\(/) roles[depth] = "вошедший"
  if (line ~ /RequireWebhookSecret\(/) withr = "вебхук-секрет"
  if (line ~ /RequireRoles\(/) { collecting = 1; withr = "" }
  if (collecting) {
    tmp = line
    while (match(tmp, /Role[A-Z][A-Za-z]*/)) {
      withr = withr (withr == "" ? "" : ",") short(substr(tmp, RSTART + 4, RLENGTH - 4))
      tmp = substr(tmp, RSTART + RLENGTH)
    }
    if (line ~ /\)\)/) collecting = 0
  }

  if (!collecting && match(line, /(Get|Post|Patch|Put|Delete)\("[^"]+"/)) {
    seg = substr(line, RSTART, RLENGTH)
    rest = substr(line, RSTART + RLENGTH)
    m = seg; sub(/\(.*/, "", m)
    p = seg; sub(/^[A-Za-z]+\("/, "", p); sub(/"$/, "", p)
    h = ""
    if (match(rest, /[a-z]+\.[A-Za-z]+/)) h = substr(rest, RSTART, RLENGTH)
    full = prefix[depth] p
    gsub(/\{[^}]*\}/, ":id", full)
    if (p != "/*") print toupper(m) "\t" full "\t" (withr != "" ? withr : roles[depth]) "\t" h
    withr = ""
  }

  tmp = line
  gsub(/"[^"]*"/, "\"\"", tmp)
  o = cnt(tmp, "{"); c = cnt(tmp, "}")
  if (o > c) {
    nd = depth + 1
    roles[nd] = (withr != "" ? withr : roles[depth])
    pf = prefix[depth]
    if (match(line, /Route\("[^"]+"/)) pf = pf substr(line, RSTART + 7, RLENGTH - 8)
    prefix[nd] = pf
    withr = ""
    depth = nd + (o - c - 1)
  } else if (c > o) {
    depth -= (c - o)
  }
}
' "$ROUTER" > "$TMP/routes.tsv"

# ---------- 2. Вызовы с фронтенда: METHOD \t path \t function ----------
NORM='
function norm(u) {
  gsub(/^["`]|["`]$/, "", u)
  sub(/\?.*/, "", u)
  # ${...} сразу после сегмента — это суффикс query (`/api/leads${suffix}`), убираем; после "/" — параметр пути
  while (match(u, /[^\/]\$\{[^}]*\}/)) u = substr(u, 1, RSTART) substr(u, RSTART + RLENGTH)
  gsub(/\$\{[^}]*\}/, ":id", u)
  return u
}
'
awk "$NORM"'
/^export (async )?function / {
  fn = $0; sub(/^export (async )?function /, "", fn); sub(/[(<].*/, "", fn)
  method = "GET"; url = ""; infn = 1
}
infn && url == "" && match($0, /["`]\/(api|healthz)[^"`]*["`]/) { url = norm(substr($0, RSTART, RLENGTH)) }
infn && match($0, /method: *"[A-Z]+"/) { m = substr($0, RSTART, RLENGTH); gsub(/method: *|"/, "", m); method = m }
infn && /^}/ { if (url != "") print method "\t" url "\t" fn; infn = 0 }
' "$API" > "$TMP/client.tsv"

# Литералы URL вне api.ts (например, EventSource в realtime.ts) считаем GET и сразу «используемыми в UI».
grep -rnoE '["`]/(api|healthz)[^"`]*["`]' "$SRC" --include='*.ts' --include='*.tsx' 2>/dev/null \
  | grep -v -e '/lib/api.ts:' -e '\.test\.tsx\?:' \
  | awk "$NORM"'{
      file = $0; sub(/:.*/, "", file); n = split(file, parts, "/")
      lit = $0; sub(/^[^:]*:[^:]*:/, "", lit)
      print "GET\t" norm(lit) "\t@" parts[n]
    }' >> "$TMP/client.tsv" || true

# ---------- 3. Использование функций api.ts в интерфейсе: function \t files ----------
cut -f3 "$TMP/client.tsv" | grep -v '^@' | sort -u | while read -r fn; do
  n=$(grep -rlw "$fn" "$SRC" --include='*.ts' --include='*.tsx' 2>/dev/null \
        | grep -v -e '/lib/api.ts$' -e '\.test\.tsx\?$' | wc -l | tr -d ' ' || true)
  printf '%s\t%s\n' "$fn" "$n"
done > "$TMP/usage.tsv"

# ---------- 4. Отчёт ----------
awk -F'\t' '
FILENAME == ARGV[1] { nr++; rm[nr] = $1; rp[nr] = $2; rr[nr] = $3; rh[nr] = $4; route[$1 " " $2] = $3; next }
FILENAME == ARGV[2] { k = $1 " " $2; cfn[k] = (cfn[k] ? cfn[k] ", " : "") $3; nc++; ck[nc] = k; cf[nc] = $3; next }
FILENAME == ARGV[3] { used[$1] = $2 + 0; next }
function ui(k,   list, n, i, any) {
  if (cfn[k] == "") return "❌ нет вызова"
  n = split(cfn[k], list, ", "); any = 0
  for (i = 1; i <= n; i++) if (substr(list[i], 1, 1) == "@" || used[list[i]] > 0) any = 1
  return any ? "✅" : "⚠️ в UI не вызывается"
}
function server_only(i) { return rr[i] == "вебхук-секрет" || rp[i] ~ /^\/api\/dev\// || rp[i] ~ /health/ }
END {
  print "# Карта функционала TopMD CRM"
  print ""
  print "Сгенерировано `scripts/feature-matrix.sh`. API → клиент фронтенда → интерфейс. Роли — из `RequireRoles` в `router.go`."
  print ""
  print "| Метод | Путь | Кому разрешено | Функция фронтенда | В интерфейсе |"
  print "|---|---|---|---|---|"
  for (i = 1; i <= nr; i++) {
    k = rm[i] " " rp[i]
    print "| " rm[i] " | `" rp[i] "` | " rr[i] " | " (cfn[k] ? "`" cfn[k] "`" : "—") " | " (server_only(i) ? "сервер-сервер" : ui(k)) " |"
  }

  print ""
  print "## Пробелы, найденные механически"
  print ""
  print "### Неполный CRUD по сущностям"
  print ""
  found = 0
  for (i = 1; i <= nr; i++) {
    if (rm[i] != "POST" || server_only(i)) continue
    p = rp[i]
    if (p !~ /^\/api\/[a-z0-9-]+$/) continue
    e = p; sub(/^\/api\//, "", e)
    item = p "/:id"
    has_get = (("GET " item) in route); has_upd = (("PATCH " item) in route) || (("PUT " item) in route); has_del = (("DELETE " item) in route)
    line = "- **" e "**: создать ✅ (" rr[i] ")"
    line = line ", карточка " (has_get ? "✅" : "❌")
    line = line ", изменить " (has_upd ? "✅" : "❌")
    if (has_del) {
      line = line ", удалить ✅ (" route["DELETE " item] ")"
      if (route["DELETE " item] != rr[i]) line = line " — ⚠️ создавать и удалять могут разные роли"
      if (ui("DELETE " item) != "✅") line = line " — ⚠️ удаление есть в API, но не в интерфейсе"
    } else {
      line = line ", удалить ❌ (нет ни удаления, ни архива в API)"
    }
    print line; found = 1
  }
  if (!found) print "_Не найдено._"

  print ""
  print "### Есть в API, но фронтенд не вызывает"
  print ""
  found = 0
  for (i = 1; i <= nr; i++) {
    if (server_only(i)) continue
    k = rm[i] " " rp[i]
    if (cfn[k] == "") { print "- `" rm[i] " " rp[i] "` (" rr[i] ")"; found = 1 }
  }
  if (!found) print "_Не найдено._"

  print ""
  print "### Функция в `api.ts` есть, но интерфейс её не вызывает"
  print ""
  found = 0
  for (i = 1; i <= nc; i++) {
    if (substr(cf[i], 1, 1) == "@") continue
    if (!(cf[i] in used) || used[cf[i]] == 0) { print "- `" cf[i] "` → `" ck[i] "`"; found = 1 }
  }
  if (!found) print "_Не найдено._"

  print ""
  print "### Фронтенд вызывает то, чего нет в API"
  print ""
  found = 0
  for (i = 1; i <= nc; i++) {
    if (!(ck[i] in route) && ck[i] !~ /health/) { print "- `" ck[i] "` из `" cf[i] "`"; found = 1 }
  }
  if (!found) print "_Не найдено._"
}
' "$TMP/routes.tsv" "$TMP/client.tsv" "$TMP/usage.tsv"
