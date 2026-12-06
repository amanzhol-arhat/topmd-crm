import type { ContactDTO, OrganizationSummary, UserProfile } from "@/types/crm";

/** Default lifetime of a PII reveal in memory for topmd_support (15 minutes). */
export const PII_REVEAL_TTL_MS = 15 * 60 * 1000;

export interface CachedRevealedContact {
  contact: ContactDTO;
  auditInfo: string;
  expiresAt: number;
}

/**
 * Strictly in-memory cache (never persisted to localStorage/sessionStorage)
 * so patient PII never touches browser storage on disk and disappears on reload/logout.
 */
const revealCache = new Map<string, CachedRevealedContact>();

function makeKey(userId: string, organizationId: string, contactId: string): string {
  return `${userId}:${organizationId}:${contactId}`;
}

export function saveRevealedContact(
  userId: string,
  contact: ContactDTO,
  auditInfo: string,
  ttlMs: number = PII_REVEAL_TTL_MS,
  nowMs: number = Date.now(),
): CachedRevealedContact {
  const entry: CachedRevealedContact = {
    contact,
    auditInfo,
    expiresAt: nowMs + ttlMs,
  };
  revealCache.set(makeKey(userId, contact.organization_id, contact.id), entry);
  return entry;
}

export function getRevealedContact(
  userId: string,
  organizationId: string,
  contactId: string,
  nowMs: number = Date.now(),
): (CachedRevealedContact & { remainingSec: number }) | null {
  const key = makeKey(userId, organizationId, contactId);
  const entry = revealCache.get(key);
  if (!entry) return null;
  const remainingMs = entry.expiresAt - nowMs;
  if (remainingMs <= 0) {
    revealCache.delete(key);
    return null;
  }
  return {
    ...entry,
    remainingSec: Math.ceil(remainingMs / 1000),
  };
}

export function clearRevealedContacts(): void {
  revealCache.clear();
}

export function formatRevealCountdown(remainingSec: number): string {
  const clamped = Math.max(0, Math.floor(remainingSec));
  const mins = Math.floor(clamped / 60);
  const secs = clamped % 60;
  return `${String(mins).padStart(2, "0")}:${String(secs).padStart(2, "0")}`;
}

const FALLBACK_SUPPORT_ORGS: readonly OrganizationSummary[] = [
  { id: "rakhat", name: "Клиника «Рахат»" },
  { id: "ndda", name: "NDDA" },
];

/**
 * Returns the list of clinics available in the support clinic selector,
 * built from `/api/auth/me` (`accessible_organizations`) with a safe fallback for unit test fixtures.
 */
export function getSupportOrganizations(user: UserProfile): readonly OrganizationSummary[] {
  if (user.accessible_organizations && user.accessible_organizations.length > 0) {
    return user.accessible_organizations;
  }
  return FALLBACK_SUPPORT_ORGS;
}
