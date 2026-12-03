// A call's reception record in Grafana (SPEC.md R128; ADR 0073), for
// admins: the monitoring stack's Loki holds one record for each call whose
// recorder said how well it was decoded, found by the call's ID. The link
// opens Grafana's Explore on Loki, asking for that ID, over the call's time
// with room either side (the record is timed at the call's end, by the
// recorder's clock). Where Grafana is comes from the admin API alone
// (GET /api/v1/admin/me), so only admins are ever told.
import { admin } from '../admin/api.ts';

/** The monitoring stack's Grafana, as the admin API gives it. */
export interface Grafana {
	url: string;
	loki_datasource: string;
}

/** How far before the call's start, and after its end, Explore looks. */
const BEFORE_MS = 5 * 60_000;
const AFTER_MS = 30 * 60_000;

/** The LogQL that finds a call's reception record. */
export function receptionQuery(callId: string): string {
	return `{service_name="radioarchive"} | radioarchive_call_id="${callId}"`;
}

/** Grafana Explore on Loki, asking for the call's reception record. */
export function receptionURL(g: Grafana, callId: string, startedAt: string, durationMs: number): string {
	const start = Date.parse(startedAt);
	const panes = {
		a: {
			datasource: g.loki_datasource,
			queries: [{ refId: 'A', datasource: { type: 'loki', uid: g.loki_datasource }, expr: receptionQuery(callId), queryType: 'range', editorMode: 'code' }],
			range: { from: String(start - BEFORE_MS), to: String(start + Math.max(0, durationMs) + AFTER_MS) }
		}
	};
	return `${g.url.replace(/\/+$/, '')}/explore?schemaVersion=1&orgId=1&panes=${encodeURIComponent(JSON.stringify(panes))}`;
}

// The admin's Grafana, asked once a page load.
let asked: Promise<Grafana | null> | undefined;

/** Where the monitoring stack's Grafana is, or null: none, or not an admin. */
export function grafana(): Promise<Grafana | null> {
	asked ??= admin<{ grafana?: Grafana }>('GET', '/me').then((a) => (a.access === 'open' && a.body?.grafana?.url ? a.body.grafana : null));
	return asked;
}
