// Quittieren eines Signalalarms: ein gemeinsamer Stand für Wand, Alarmliste und die allgemeine Alarmleiste.
import { apiFetch, t } from "../host.ts";
import { fail } from "./mcr-dom.ts";

/** Quittiert nacheinander; Fehler werden einmal gemeldet. */
export async function ackAlarms(list: { eventId: string; id: string }[]): Promise<boolean> {
  let error = "";
  for (const a of list) {
    try {
      const res = await apiFetch(`/api/v1/mcr/events/${a.eventId}/alarms/${a.id}/ack`, { method: "POST", headers: { "Content-Type": "application/json" }, body: "{}" });
      if (!res.ok) error = String(((await res.json().catch(() => ({}))) as { error?: string }).error ?? res.status);
    } catch (e) {
      error = String(e);
    }
  }
  if (error) fail(t("mcr.ack.failed", { error }));
  return !error;
}
