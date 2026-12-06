#!/usr/bin/env bash
set -euo pipefail

QUERIES_DIR="backend/internal/db/queries"
if [ ! -d "$QUERIES_DIR" ]; then
  echo "[check-tenancy] $QUERIES_DIR not found yet, skipping."
  exit 0
fi

# Доменные таблицы, требующие organization_id в каждом запросе (если нет маркера -- tenancy:global)
TABLES="contacts|contact_events|leads|dialogs|tasks|projects|kb_items|documents|automation_rules|audit_logs"
FAILED=0

while IFS= read -r file; do
  if ! awk -v tables="$TABLES" -v fname="$file" '
    function check_block(   norm, sql_no_comments, touches, has_org) {
      if (block_sql == "") return

      # Убираем строковые SQL-комментарии, чтобы комментарий не маскировался под organization_id
      sql_no_comments = block_sql
      gsub(/--[^\n]*/, "", sql_no_comments)
      norm = tolower(sql_no_comments)
      gsub(/[[:space:]]+/, " ", norm)

      touches = (norm ~ "(from|join|update|into) (only )?([a-z_][a-z0-9_]*\\.)?(" tables ")([^a-z0-9_]|$)") || \
                (norm ~ "from [^;]*, ?([a-z_][a-z0-9_]*\\.)?(" tables ")([^a-z0-9_]|$)")

      if (touches && !block_global) {
        has_org = (norm ~ "(^|[^a-z0-9_])organization_id([^a-z0-9_]|$)")
        if (!has_org) {
          printf "ERROR: %s:%d (%s) touches tenant tables without organization_id filter!\n", fname, block_line, block_name > "/dev/stderr"
          err = 1
        }
      }
    }

    BEGIN {
      block_name = "<unnamed>"
      block_line = 1
      block_sql = ""
      block_global = 0
      pending_global = 0
      stmt_ended = 1
      err = 0
    }

    {
      line = $0
      low = tolower(line)

      if (low ~ /^[[:space:]]*--[[:space:]]*name:[[:space:]]*/) {
        check_block()
        block_name = line
        sub(/^[[:space:]]*--[[:space:]]*name:[[:space:]]*/, "", block_name)
        sub(/[[:space:]]+.*$/, "", block_name)
        block_line = NR
        block_sql = ""
        block_global = pending_global
        pending_global = 0
        stmt_ended = 0
        next
      }

      if (low ~ /--[[:space:]]*tenancy:global([^a-z0-9_]|$)/) {
        if (stmt_ended) {
          pending_global = 1
        } else {
          block_global = 1
        }
      }

      if (low !~ /^[[:space:]]*$/ && low !~ /^[[:space:]]*--/) {
        if (block_sql == "") {
          if (stmt_ended) {
            block_name = "<unnamed>"
            block_line = NR
            block_global = pending_global
            pending_global = 0
          }
          stmt_ended = 0
        }
        block_sql = block_sql "\n" line
        code_part = line
        sub(/--.*$/, "", code_part)
        if (code_part ~ /;[[:space:]]*$/) {
          stmt_ended = 1
        }
      }
    }

    END {
      check_block()
      exit err
    }
  ' "$file"; then
    FAILED=1
  fi
done < <(find "$QUERIES_DIR" -type f -name "*.sql" | sort)

exit $FAILED
