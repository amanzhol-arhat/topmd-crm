import {
  useMemo,
  useRef,
  useState,
  type ChangeEvent,
  type KeyboardEvent,
} from "react";
import { cn } from "@/lib/utils";

export const MAX_PROJECT_TAGS = 12;
export const MAX_PROJECT_TAG_LENGTH = 40;

interface TagInputProps {
  id?: string;
  value: string[];
  onChange: (tags: string[]) => void;
  suggestions?: string[];
  maxTags?: number;
  maxTagLength?: number;
  placeholder?: string;
  disabled?: boolean;
}

export function TagInput({
  id,
  value,
  onChange,
  suggestions = [],
  maxTags = MAX_PROJECT_TAGS,
  maxTagLength = MAX_PROJECT_TAG_LENGTH,
  placeholder = "Введите тег и нажмите Enter или запятую",
  disabled = false,
}: TagInputProps) {
  const [draft, setDraft] = useState("");
  const [hint, setHint] = useState<string | null>(null);
  const inputRef = useRef<HTMLInputElement>(null);

  const selectedLower = useMemo(
    () => new Set(value.map((t) => t.trim().toLowerCase())),
    [value],
  );

  const availableSuggestions = useMemo(() => {
    const seen = new Set<string>();
    const out: string[] = [];
    for (const raw of suggestions) {
      const t = raw.trim();
      if (!t) continue;
      const key = t.toLowerCase();
      if (selectedLower.has(key) || seen.has(key)) continue;
      seen.add(key);
      out.push(t);
    }
    return out;
  }, [suggestions, selectedLower]);

  const commitParts = (rawParts: string[]): boolean => {
    const next = [...value];
    const seen = new Set(value.map((t) => t.trim().toLowerCase()));
    let nextHint: string | null = null;
    let rejectedTooLong = false;

    for (const raw of rawParts) {
      const t = raw.trim();
      if (!t) continue;
      if (t.length > maxTagLength) {
        nextHint = `Тег не длиннее ${maxTagLength} символов`;
        rejectedTooLong = true;
        continue;
      }
      const key = t.toLowerCase();
      if (seen.has(key)) {
        continue;
      }
      if (next.length >= maxTags) {
        nextHint = `Максимум ${maxTags} тегов`;
        break;
      }
      seen.add(key);
      next.push(t);
    }

    setHint(nextHint);
    if (next.length !== value.length) {
      onChange(next);
    }
    return !rejectedTooLong;
  };

  const handleKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (disabled) return;
    if (e.key === "Enter" || e.key === ",") {
      e.preventDefault();
      if (!draft.trim()) {
        setDraft("");
        setHint(null);
        return;
      }
      const ok = commitParts(draft.split(","));
      if (ok) {
        setDraft("");
      }
      return;
    }

    if (e.key === "Backspace" && draft === "" && value.length > 0) {
      e.preventDefault();
      setHint(null);
      onChange(value.slice(0, -1));
    }
  };

  const handleChange = (e: ChangeEvent<HTMLInputElement>) => {
    const raw = e.target.value;
    setHint(null);
    if (raw.includes(",")) {
      const parts = raw.split(",");
      const tail = parts.pop() ?? "";
      commitParts(parts);
      setDraft(tail);
      return;
    }
    setDraft(raw);
  };

  const handleRemove = (tagToRemove: string) => {
    if (disabled) return;
    setHint(null);
    onChange(value.filter((t) => t !== tagToRemove));
  };

  const handleSuggestionClick = (suggestion: string) => {
    if (disabled) return;
    commitParts([suggestion]);
    inputRef.current?.focus();
  };

  const atLimit = value.length >= maxTags;

  return (
    <div className="space-y-2">
      <div
        onClick={() => inputRef.current?.focus()}
        className={cn(
          "flex min-h-9 w-full flex-wrap items-center gap-1.5 rounded-xl border border-default bg-surface px-2.5 py-1.5 text-sm text-ink transition-colors focus-within:border-primary focus-within:ring-2 focus-within:ring-primary/20",
          disabled && "cursor-not-allowed bg-surface-subtle opacity-70",
        )}
      >
        {value.map((tag) => (
          <span
            key={tag}
            data-testid="selected-tag"
            className="inline-flex items-center gap-1 rounded-full border border-primary-border bg-primary-soft px-2.5 py-0.5 text-xs font-medium text-primary-strong"
          >
            <span>{tag}</span>
            <button
              type="button"
              disabled={disabled}
              onClick={(e) => {
                e.stopPropagation();
                handleRemove(tag);
              }}
              aria-label={`Удалить тег ${tag}`}
              className="ml-0.5 inline-flex h-4 w-4 items-center justify-center rounded-full text-primary-strong/80 transition-colors hover:bg-primary/15 hover:text-primary-hover cursor-pointer disabled:cursor-not-allowed"
            >
              ×
            </button>
          </span>
        ))}

        <input
          ref={inputRef}
          id={id}
          type="text"
          value={draft}
          disabled={disabled}
          onChange={handleChange}
          onKeyDown={handleKeyDown}
          placeholder={value.length === 0 ? placeholder : atLimit ? `Достигнут лимит (${maxTags})` : "Добавить тег..."}
          aria-label="Ввод тегов"
          className="min-w-[140px] flex-1 bg-transparent py-0.5 text-sm text-ink placeholder:text-muted/80 focus:outline-none disabled:cursor-not-allowed"
        />
      </div>

      <div className="flex items-center justify-between gap-2 text-[11px]">
        <span className={hint ? "text-danger-strong" : "text-muted"} role={hint ? "alert" : undefined}>
          {hint ?? "Добавление по Enter или запятой (,)"}
        </span>
        <span className="shrink-0 font-mono text-muted tabular-nums">
          {value.length}/{maxTags}
        </span>
      </div>

      {availableSuggestions.length > 0 && (
        <div className="space-y-1">
          <div className="text-[11px] font-medium text-muted">
            Существующие теги:
          </div>
          <div
            data-testid="tag-suggestions"
            className="flex flex-wrap gap-1.5"
          >
            {availableSuggestions.map((tag) => (
              <button
                key={tag}
                type="button"
                disabled={disabled || atLimit}
                onMouseDown={(e) => e.preventDefault()}
                onClick={() => handleSuggestionClick(tag)}
                aria-label={`Добавить тег ${tag}`}
                className="inline-flex items-center gap-1 rounded-full border border-primary/20 bg-surface-muted px-2.5 py-0.5 text-xs text-body transition-colors hover:border-primary/50 hover:bg-primary-soft hover:text-primary-strong cursor-pointer disabled:cursor-not-allowed disabled:opacity-50"
              >
                <span aria-hidden="true" className="text-muted">
                  +
                </span>
                <span>{tag}</span>
              </button>
            ))}
          </div>
        </div>
      )}
    </div>
  );
}
