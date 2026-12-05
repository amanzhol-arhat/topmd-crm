import type { RealtimeEvent, RealtimeEventType } from "@/types/crm";

export interface RealtimeSubscriptionOptions {
  organizationId?: string;
  onEvent: (event: RealtimeEvent) => void;
  onConnected?: (info: { organization_id?: string; channel?: string }) => void;
}

const STREAM_EVENTS: readonly RealtimeEventType[] = [
  "lead.created",
  "lead.updated",
  "dialog.message",
  "dialog.state_changed",
] as const;

/**
 * Connects to GET /api/events/stream (Valkey Pub/Sub -> SSE) for tenant-scoped live updates.
 * Returns a cleanup callback that closes the underlying EventSource.
 */
export function subscribeRealtimeEvents(
  options: RealtimeSubscriptionOptions,
): () => void {
  if (typeof window === "undefined" || typeof EventSource === "undefined") {
    return () => {};
  }

  const qs = options.organizationId
    ? `?organization_id=${encodeURIComponent(options.organizationId)}`
    : "";
  const es = new EventSource(`/api/events/stream${qs}`, {
    withCredentials: true,
  });

  const handleNamedEvent = (rawEvent: Event) => {
    const msg = rawEvent as MessageEvent<string>;
    if (!msg.data) return;
    try {
      const parsed = JSON.parse(msg.data) as RealtimeEvent;
      if (parsed && typeof parsed.type === "string") {
        options.onEvent(parsed);
      }
    } catch {
      // Ignore malformed SSE frames.
    }
  };

  for (const eventName of STREAM_EVENTS) {
    es.addEventListener(eventName, handleNamedEvent);
  }

  const handleConnected = (rawEvent: Event) => {
    if (!options.onConnected) return;
    const msg = rawEvent as MessageEvent<string>;
    try {
      const parsed = msg.data
        ? (JSON.parse(msg.data) as {
            organization_id?: string;
            channel?: string;
          })
        : {};
      options.onConnected(parsed);
    } catch {
      options.onConnected({});
    }
  };
  es.addEventListener("connected", handleConnected);

  return () => {
    for (const eventName of STREAM_EVENTS) {
      es.removeEventListener(eventName, handleNamedEvent);
    }
    es.removeEventListener("connected", handleConnected);
    es.close();
  };
}
