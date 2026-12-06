import {
  AlertCircle,
  ChevronRight,
  Loader2,
  RefreshCw,
  Search,
  Shield,
} from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import { ContactCard } from "@/components/contacts/ContactCard";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { ApiError, listContacts } from "@/lib/api";
import { displayOrDash, formatDateTime } from "@/lib/format";
import { getSupportOrganizations } from "@/lib/piiRevealCache";
import { buildPath, useAppRouter } from "@/lib/router";
import { cn } from "@/lib/utils";
import type { ContactListItemDTO, UserProfile } from "@/types/crm";
import { contactLanguageLabel } from "./contactUtils";

interface ContactsPageProps {
  user: UserProfile;
  searchQuery: string;
  realtimeTick?: number;
}

const SEARCH_DEBOUNCE_MS = 250;

/**
 * «Контакты»: patients of the clinic with search by name / phone / Instagram,
 * and the patient card at `/contacts/:id` (all leads, dialogs, 1C bookings, corrections).
 */
export function ContactsPage({
  user,
  searchQuery,
  realtimeTick = 0,
}: ContactsPageProps) {
  const canAccess = user.role !== "topmd_team";
  const isSupport = user.role === "topmd_support";

  const { section, params, query, navigate } = useAppRouter();
  // Only /contacts/:id is a patient card; ignore params while the app switches to another section.
  const selectedContactId = section === "contacts" ? (params[0] ?? null) : null;
  const supportOrg = isSupport ? (query.get("org") ?? "") : "";

  const [contacts, setContacts] = useState<ContactListItemDTO[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const requestSeq = useRef(0);

  const trimmedQuery = searchQuery.trim();

  const fetchContacts = useCallback(async () => {
    if (!canAccess) return;
    const seq = ++requestSeq.current;
    setLoading(true);
    setError(null);
    try {
      const items = await listContacts({
        q: trimmedQuery,
        organizationId: supportOrg || undefined,
      });
      if (seq !== requestSeq.current) return;
      setContacts(items);
    } catch (err) {
      if (seq !== requestSeq.current) return;
      setError(
        err instanceof ApiError ? err.message : "Не удалось загрузить контакты",
      );
    } finally {
      if (seq === requestSeq.current) setLoading(false);
    }
  }, [canAccess, trimmedQuery, supportOrg]);

  useEffect(() => {
    if (selectedContactId) return;
    const timer = window.setTimeout(
      () => void fetchContacts(),
      trimmedQuery ? SEARCH_DEBOUNCE_MS : 0,
    );
    return () => window.clearTimeout(timer);
  }, [fetchContacts, selectedContactId, trimmedQuery, realtimeTick]);

  const openContact = (contact: ContactListItemDTO) => {
    navigate(
      buildPath(["contacts", contact.id], {
        org: isSupport ? contact.organization_id : null,
      }),
    );
  };

  if (!canAccess) {
    return (
      <div className="flex-1 overflow-y-auto p-6">
        <Card className="mx-auto max-w-2xl">
          <CardHeader>
            <CardTitle>Раздел «Контакты» недоступен для роли Команда TopMD</CardTitle>
          </CardHeader>
          <CardContent className="text-sm text-body">
            Персональные данные пациентов клиник видят только сотрудники
            клиники и поддержка TopMD (в маскированном виде).
          </CardContent>
        </Card>
      </div>
    );
  }

  if (selectedContactId) {
    return (
      <ContactCard
        key={selectedContactId}
        user={user}
        contactId={selectedContactId}
        organizationId={supportOrg || undefined}
        realtimeTick={realtimeTick}
        onBack={() =>
          navigate(buildPath(["contacts"], { org: supportOrg || null }))
        }
      />
    );
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
      <div className="shrink-0 space-y-3 px-5 pt-4 pb-3">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h1 className="text-lg font-semibold text-ink">Контакты</h1>
            <p className="text-xs text-muted">
              Пациенты клиники и все их обращения. Ищите по имени, телефону или
              Instagram в строке поиска сверху.
            </p>
          </div>
          <div className="flex items-center gap-2">
            {isSupport && (
              <select
                aria-label="Клиника для просмотра"
                value={supportOrg}
                onChange={(e) =>
                  navigate(
                    buildPath(["contacts"], { org: e.target.value || null }),
                    { replace: true },
                  )
                }
                className="h-8 rounded-full border border-primary/20 bg-surface px-3 text-xs text-ink focus:border-primary focus:outline-none"
              >
                <option value="">Все доступные клиники</option>
                {getSupportOrganizations(user).map((org) => (
                  <option key={org.id} value={org.id}>
                    {org.name}
                  </option>
                ))}
              </select>
            )}
            <Button
              variant="outline"
              size="sm"
              onClick={() => void fetchContacts()}
              disabled={loading}
              aria-label="Обновить контакты"
            >
              <RefreshCw className={cn("h-3.5 w-3.5", loading && "animate-spin")} />
              Обновить
            </Button>
          </div>
        </div>

        {isSupport && (
          <div className="flex items-center gap-2 rounded-xl border border-primary/20 bg-surface px-3.5 py-2 text-xs text-body shadow-2xs">
            <Shield className="h-3.5 w-3.5 text-primary" />
            <span>
              Режим поддержки TopMD: только чтение, имена и телефоны
              маскируются, поиск по персональным данным отключён. Раскрытие —
              в карточке пациента с указанием причины.
            </span>
          </div>
        )}

        <div
          data-testid="contacts-summary"
          className="flex items-center gap-2 text-xs text-muted"
        >
          <Search className="h-3.5 w-3.5" />
          {trimmedQuery ? (
            <span>
              Найдено по запросу «{trimmedQuery}»:{" "}
              <strong className="font-mono font-semibold text-ink tabular-nums">
                {contacts.length}
              </strong>
            </span>
          ) : (
            <span>
              Пациентов:{" "}
              <strong className="font-mono font-semibold text-ink tabular-nums">
                {contacts.length}
              </strong>
            </span>
          )}
        </div>

        {error && (
          <div
            role="alert"
            className="flex items-start gap-2 rounded-md border border-danger-border bg-danger-bg px-3 py-2 text-xs text-danger-strong"
          >
            <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
            <span>{error}</span>
          </div>
        )}
      </div>

      <div className="min-h-0 flex-1 overflow-y-auto px-5 pb-5">
        <div className="rounded-2xl border border-primary/20 bg-surface shadow-sm">
          {loading && contacts.length === 0 ? (
            <div className="flex items-center justify-center gap-2 p-8 text-sm text-muted">
              <Loader2 className="h-4 w-4 animate-spin text-primary" />
              Загружаем контакты...
            </div>
          ) : contacts.length === 0 ? (
            <div className="p-8 text-center text-sm text-muted">
              {trimmedQuery
                ? isSupport
                  ? "Ничего не найдено. Поиск по имени и телефону для поддержки отключён — ищите по филиалу."
                  : "Пациент не найден. Проверьте номер или попробуйте часть имени."
                : "В базе клиники пока нет пациентов"}
            </div>
          ) : (
            <table className="w-full text-sm" aria-label="Список пациентов">
              <thead>
                <tr className="border-b border-divider text-left text-[11px] font-semibold tracking-widest text-muted uppercase">
                  <th className="px-4 py-2.5 font-semibold">Пациент</th>
                  <th className="px-4 py-2.5 font-semibold">Телефон / Instagram</th>
                  <th className="hidden px-4 py-2.5 font-semibold md:table-cell">Филиал</th>
                  <th className="px-4 py-2.5 text-right font-semibold">Заявок</th>
                  <th className="hidden px-4 py-2.5 font-semibold lg:table-cell">
                    Последнее обращение
                  </th>
                  <th className="w-8" aria-hidden />
                </tr>
              </thead>
              <tbody className="divide-y divide-divider">
                {contacts.map((contact) => (
                  <tr
                    key={contact.id}
                    data-testid="contact-row"
                    tabIndex={0}
                    onClick={() => openContact(contact)}
                    onKeyDown={(e) => {
                      if (e.key === "Enter" || e.key === " ") {
                        e.preventDefault();
                        openContact(contact);
                      }
                    }}
                    className="cursor-pointer transition-colors hover:bg-surface-subtle focus-visible:bg-surface-subtle focus-visible:outline-none"
                  >
                    <td className="px-4 py-2.5">
                      <div className="font-medium text-ink">
                        {displayOrDash(contact.display_name)}
                      </div>
                      <div className="text-xs text-muted">
                        {contactLanguageLabel(contact.language)}
                        {isSupport && ` · ${contact.organization_id}`}
                      </div>
                    </td>
                    <td className="px-4 py-2.5 font-mono text-xs text-body tabular-nums">
                      <div>{displayOrDash(contact.phone)}</div>
                      {contact.ig_username && (
                        <div className="text-muted">{contact.ig_username}</div>
                      )}
                    </td>
                    <td className="hidden px-4 py-2.5 text-body md:table-cell">
                      {displayOrDash(contact.last_filial)}
                    </td>
                    <td className="px-4 py-2.5 text-right font-mono text-ink tabular-nums">
                      {contact.leads_count}
                    </td>
                    <td className="hidden px-4 py-2.5 font-mono text-xs text-muted tabular-nums lg:table-cell">
                      {formatDateTime(contact.last_lead_at)}
                    </td>
                    <td className="px-2 text-muted">
                      <ChevronRight className="h-4 w-4" />
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      </div>
    </div>
  );
}
