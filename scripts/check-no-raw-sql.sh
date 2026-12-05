#!/usr/bin/env bash
set -euo pipefail

BACKEND_DIR="backend/internal"
if [ ! -d "$BACKEND_DIR" ]; then
  echo "[check-no-raw-sql] $BACKEND_DIR not found yet, skipping."
  exit 0
fi

# Запрещаем сырые SELECT/INSERT/UPDATE/DELETE/WITH (CTE) в .go файлах
# вне сгенерированного sqlc-пакета и тестов (включая backticks и многострочные литералы).
FAILED=0

while IFS= read -r file; do
  if ! awk -v fname="$file" '
    function check_literal(lit, start_line,   norm, snippet) {
      norm = tolower(lit)
      # Убираем возможные SQL-комментарии внутри многострочного литерала
      gsub(/--[^\n]*/, " ", norm)
      gsub(/[[:space:]]+/, " ", norm)
      sub(/^[[:space:]]+/, "", norm)

      if (norm ~ /^(select[[:space:]]+|insert[[:space:]]+into[[:space:]]+|update[[:space:]]+[a-z0-9_."%]+[[:space:]]+set[[:space:]]+|delete[[:space:]]+from[[:space:]]+|with([[:space:]]+recursive)?[[:space:]]+[a-z_][a-z0-9_]*[[:space:]]+as[[:space:]]*\()/) {
        snippet = lit
        gsub(/[[:space:]]+/, " ", snippet)
        sub(/^[[:space:]]+/, "", snippet)
        if (length(snippet) > 90) {
          snippet = substr(snippet, 1, 90) "..."
        }
        printf "%s:%d: %s\n", fname, start_line, snippet > "/dev/stderr"
        found = 1
      }
    }

    BEGIN {
      state = "code"
      lit = ""
      lit_line = 0
      found = 0
    }

    {
      line = $0
      n = length(line)
      i = 1
      while (i <= n) {
        c = substr(line, i, 1)
        c2 = (i < n) ? substr(line, i, 2) : ""

        if (state == "code") {
          if (c2 == "//") {
            break
          } else if (c2 == "/*") {
            state = "block_comment"
            i += 2
            continue
          } else if (c == "\"") {
            state = "dquote"
            lit = ""
            lit_line = NR
            i++
            continue
          } else if (c == "`") {
            state = "backtick"
            lit = ""
            lit_line = NR
            i++
            continue
          } else if (c == "\047") {
            state = "rune"
            i++
            continue
          }
          i++
        } else if (state == "rune") {
          if (c == "\\") {
            i += 2
            continue
          } else if (c == "\047") {
            state = "code"
            i++
            continue
          }
          i++
        } else if (state == "block_comment") {
          if (c2 == "*/") {
            state = "code"
            i += 2
            continue
          }
          i++
        } else if (state == "dquote") {
          if (c == "\\") {
            lit = lit substr(line, i, 2)
            i += 2
            continue
          } else if (c == "\"") {
            check_literal(lit, lit_line)
            state = "code"
            lit = ""
            i++
            continue
          } else {
            lit = lit c
            i++
          }
        } else if (state == "backtick") {
          if (c == "`") {
            check_literal(lit, lit_line)
            state = "code"
            lit = ""
            i++
            continue
          } else {
            lit = lit c
            i++
          }
        }
      }
      if (state == "backtick") {
        lit = lit "\n"
      } else if (state == "dquote" || state == "rune") {
        state = "code"
        lit = ""
      }
    }

    END {
      exit found
    }
  ' "$file"; then
    FAILED=1
  fi
done < <(find "$BACKEND_DIR" -type f -name "*.go" ! -name "*_test.go" ! -path "*/sqlc/*" | sort)

if [ "$FAILED" -ne 0 ]; then
  echo "ERROR: Raw SQL detected in Go code. Move queries to backend/internal/db/queries/*.sql." >&2
  exit 1
fi
