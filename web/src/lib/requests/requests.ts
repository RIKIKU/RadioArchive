// Alias requests (SPEC.md R131-R136; issue #205, ADR 0077), as PagerArchive's
// M6 has them for capcodes: a radio's page, a listener's requests (the
// account's API, /api/v1/account/alias-requests) and their review (the
// admin API). The server checks everything again and says what's wrong;
// these are the shapes, the words, and the rules checked as typed.

/** A request as the account's API and the admin API give it. */
export interface AliasRequest {
	id: number;
	kind: 'add' | 'change' | 'delete';
	system: { id: number; label: string; name: string };
	unit: number;
	/** The alias asked for (add and change). */
	alias: string | null;
	/** The radio's alias when it was asked (change, delete). */
	alias_was: string | null;
	/** The radio's own alias now; null for no unit of its own, '' for one with none. */
	current: string | null;
	note: string | null;
	status: 'waiting' | 'approved' | 'rejected' | 'withdrawn' | 'unit_deleted';
	feedback: string | null;
	changed_since_requested: boolean;
	now_aliased_as: string | null;
	/** "name (email)": the admin API's alone. */
	requested_by?: string;
	reviewed_by?: string;
	created_at: string;
	updated_at: string;
	closed_at: string | null;
}

/** A radio as its page shows it (GET /api/v1/units/{unit}). */
export interface Unit {
	system: { id: number; label: string; name: string };
	id: number;
	/** Its own alias; null for none. */
	alias: string | null;
	/** For a radio with no unit of its own, the range alias its calls show it by. */
	in?: string;
}

/** One change of a radio's alias (the admin API's history). */
export interface HistoryEntry {
	id: number;
	action: 'created' | 'changed' | 'deleted';
	alias_before: string | null;
	alias_after: string | null;
	via: string;
	by: string;
	requested_by?: string;
	at: string;
}

/** A refusal's body (R78). */
export interface Refusal {
	error: string;
	message: string;
}

/** The longest alias, in bytes; the longest note or feedback, in characters (R133). */
export const MAX_ALIAS = 100;
export const MAX_TEXT = 500;

/** The address of a radio's page: "/units/5001", or "/units/2.5001" where there are several systems. */
export const unitHref = (unit: number, system?: number) => `/units/${system === undefined ? '' : `${system}.`}${unit}`;

/** The radio's answer's path, from its page's. */
export const unitAPI = (key: string) => `/api/v1/units/${encodeURIComponent(key)}`;

/** What's wrong with an alias as typed, in words, or undefined (R133: the server's rule). */
export function aliasProblem(typed: string): string | undefined {
	const s = typed.trim();
	if (!s) return 'Give the alias.';
	if (new TextEncoder().encode(s).length > MAX_ALIAS) return `Keep the alias to ${MAX_ALIAS} characters.`;
	if (/\p{Cc}/u.test(s)) return "An alias can't hold control characters.";
	if (s.includes(';')) return 'An alias can\'t hold ";".';
	if ('=+-@'.includes(s[0])) return 'An alias can\'t start with "=", "+", "-" or "@".';
	return undefined;
}

/** What's wrong with a note as typed, or undefined. */
export const noteProblem = (typed: string): string | undefined =>
	[...typed.trim()].length > MAX_TEXT ? `Keep the note to ${MAX_TEXT} characters.` : undefined;

/** A request's status in words. */
export const statusText: Record<AliasRequest['status'], string> = {
	waiting: 'Waiting',
	approved: 'Approved',
	rejected: 'Rejected',
	withdrawn: 'Withdrawn',
	unit_deleted: 'Closed: unit deleted'
};

/** What a request asks, as its title: 'New alias for 5007', 'Change "Engine 1" (5001)', 'Delete "Engine 1" (5001)'. */
export function titleOf(r: AliasRequest): string {
	const name = r.current || r.alias_was || '';
	if (r.kind === 'add') return `New alias for ${r.unit}`;
	return `${r.kind === 'delete' ? 'Delete' : 'Change'} “${name}” (${r.unit})`;
}

/** The rows of a request's Current | Proposed table; changed rows are marked. */
export function rowsOf(r: AliasRequest): { field: string; cur: string; next: string; changed: boolean }[] {
	if (r.kind === 'delete') return [{ field: 'Alias', cur: r.current ? `“${r.current}”` : '', next: 'Deleted', changed: true }];
	return [{ field: 'Alias', cur: r.current ?? '', next: r.alias ?? '', changed: true }];
}

/** The answer of a call to the API: its status and its JSON body. */
export interface Answer<T> {
	status: number;
	body?: T;
}

async function call<T>(method: string, path: string, body?: unknown): Promise<Answer<T>> {
	let r: Response;
	try {
		r = await fetch(path, {
			method,
			headers: body === undefined ? { Accept: 'application/json' } : { Accept: 'application/json', 'Content-Type': 'application/json' },
			body: body === undefined ? undefined : JSON.stringify(body)
		});
	} catch {
		return { status: 0 };
	}
	let parsed: T | undefined;
	try {
		parsed = (await r.json()) as T;
	} catch {
		parsed = undefined;
	}
	return { status: r.status, body: parsed };
}

/** The refusal's words, or a general one. */
export function refusalText(a: Answer<unknown>): string {
	const b = a.body as Refusal | undefined;
	if (a.status >= 400 && a.status < 500 && b?.message) return b.message;
	return "Couldn't reach the server just now. Try again in a minute.";
}

const MINE = '/api/v1/account/alias-requests';

/** The signed-in listener's requests, newest first. */
export const myRequests = () => call<{ requests: AliasRequest[] }>('GET', MINE);

/** Makes a request. */
export const submitRequest = (b: { kind: AliasRequest['kind']; system: number; unit: number; alias?: string; note?: string }) =>
	call<{ id: number } | Refusal>('POST', MINE, b);

/** Edits one's own waiting request. */
export const editRequest = (id: number, b: { alias?: string; note?: string }) => call<Refusal>('PUT', `${MINE}/${id}`, b);

/** Withdraws one's own waiting request. */
export const withdrawRequest = (id: number) => call<Refusal>('POST', `${MINE}/${id}/withdraw`);

/** A radio's page's answer. */
export const unitOf = (key: string) => call<Unit | Refusal>('GET', unitAPI(key));
