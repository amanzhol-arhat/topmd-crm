import {
  CONTACT_FIELD_LABELS,
  CONTACT_LANGUAGES,
  type ContactDTO,
  type ContactField,
  type ContactFieldChange,
  type UpdateContactPayload,
} from "@/types/crm";

export function contactLanguageLabel(language: string | null | undefined): string {
  if (!language) return "—";
  return CONTACT_LANGUAGES.find((item) => item.id === language)?.label ?? language;
}

export function bookingActionLabel(action: string): string {
  switch (action) {
    case "lead.book_1c":
      return "Запись";
    case "lead.cancel_1c":
      return "Отмена";
    case "lead.reschedule_1c":
      return "Перенос";
    default:
      return "Событие 1С";
  }
}

function changeValue(field: string, value: string | null): string {
  if (value === null || value.trim() === "") return "—";
  return field === "language" ? contactLanguageLabel(value) : value;
}

/** «Имя: «Айгуль Нурланова» → «Айгуль Нурланқызы»», or «Имя изменено (скрыто)» for masked PII. */
export function describeContactChange(change: ContactFieldChange): string {
  const label =
    CONTACT_FIELD_LABELS[change.field as ContactField] ?? change.field;
  if (change.masked) {
    return `${label} изменено (скрыто)`;
  }
  return `${label}: ${changeValue(change.field, change.from)} → ${changeValue(change.field, change.to)}`;
}

export interface ContactFormValues {
  display_name: string;
  phone: string;
  ig_username: string;
  language: string;
  last_filial: string;
}

export function contactToFormValues(contact: ContactDTO): ContactFormValues {
  return {
    display_name: contact.display_name ?? "",
    phone: contact.phone ?? "",
    ig_username: contact.ig_username ?? "",
    language: contact.language || "ru",
    last_filial: contact.last_filial ?? "",
  };
}

/** Builds a PATCH payload with only the fields the operator actually changed. */
export function buildContactPatch(
  initial: ContactFormValues,
  values: ContactFormValues,
): UpdateContactPayload {
  const patch: UpdateContactPayload = {};
  (Object.keys(values) as (keyof ContactFormValues)[]).forEach((key) => {
    if (values[key].trim() !== initial[key].trim()) {
      patch[key] = values[key].trim();
    }
  });
  return patch;
}
