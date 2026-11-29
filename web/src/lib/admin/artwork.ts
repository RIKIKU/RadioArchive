// The Artwork page's requests and words (SPEC.md R118-R123; ADR 0061):
// uploading a talkgroup's or a group's picture and the regions' GeoJSON,
// which go as they are, not as JSON, and what the admin API answers.
import { ADMIN_API, accessOf, type Answer } from './api.ts';

/** The guidance the page gives, from the server's limits (internal/artwork). */
export const IDEAL_SIDE = 512;
export const MAX_SIDE = 1024;
export const MAX_UPLOAD_MB = 8;
export const MAX_REGIONS_MB = 64;
/** What a picture's file may be. */
export const PICTURE_TYPES = 'image/png,image/jpeg,image/webp,image/svg+xml,.png,.jpg,.jpeg,.webp,.svg';

/** A picture as kept. */
export interface KeptImage {
	id: string;
	content_type: string;
	size: number;
	source_width: number;
	source_height: number;
	format: string;
}

/** An upload's answer. */
export interface Upload {
	image: KeptImage;
	notes: string[];
}

/** GET …/talkgroups/{talkgroup}/picture: which picture it gets, and why. */
export interface Picture {
	kind: 'talkgroup' | 'region' | 'group' | 'initials';
	from: string;
	alt: string;
	credit: string | null;
	url: string;
	dark_url: string;
}

/** GET /regions. */
export interface Regions {
	credit: string;
	version: string;
	updated_at: string | null;
	regions: { name: string; talkgroups: number; url: string; dark_url: string }[];
}

/** PUT /regions's answer. */
export interface RegionsUpload {
	name_property: string;
	properties: string[];
	regions: string[];
	skipped: number;
	removed: string[];
	talkgroups_cleared: number;
}

/** GET /regions/suggestions. */
export interface Suggestion {
	system_id: number;
	talkgroup_id: number;
	label: string;
	name: string;
	state: string;
	region: string;
	why: string;
}

/** Sends a file to the admin API as it is: a picture, or the regions' GeoJSON. */
export async function send<T>(method: 'PUT', path: string, file: Blob): Promise<Answer<T>> {
	let r: Response;
	try {
		r = await fetch(ADMIN_API + path, { method, headers: { Accept: 'application/json', 'Content-Type': file.type || 'application/octet-stream' }, body: file });
	} catch {
		return { status: 0, access: 'unavailable' };
	}
	let body: T | undefined;
	try {
		body = (await r.json()) as T;
	} catch {
		body = undefined;
	}
	return { status: r.status, access: accessOf(r.status), body };
}

/**
 * The properties a GeoJSON file's features have, read in the browser so
 * the admin can choose the one that names its regions before sending it.
 * Undefined when it isn't a FeatureCollection.
 */
export function propertiesOf(text: string): { properties: string[]; features: number } | undefined {
	let fc: unknown;
	try {
		fc = JSON.parse(text);
	} catch {
		return undefined;
	}
	if (!fc || typeof fc !== 'object' || (fc as { type?: unknown }).type !== 'FeatureCollection') return undefined;
	const features = (fc as { features?: unknown }).features;
	if (!Array.isArray(features)) return undefined;
	const props = new Set<string>();
	for (const f of features) {
		const p = (f as { properties?: Record<string, unknown> } | null)?.properties;
		if (p && typeof p === 'object') for (const [k, v] of Object.entries(p)) if (typeof v === 'string' || typeof v === 'number') props.add(k);
	}
	return { properties: [...props].sort(), features: features.length };
}

/** The property that names a file's regions, as the server would pick it: one ending in "name", else the first. */
export function likelyName(properties: string[]): string {
	return properties.find((p) => /name$/i.test(p)) ?? properties[0] ?? '';
}

/** A talkgroup in words: "1001 DISP N, Dispatch North". */
export const talkgroupWords = (t: { id: number; label: string; name: string }) => [`${t.id}`, t.label].filter(Boolean).join(' ') + (t.name ? `, ${t.name}` : '');
