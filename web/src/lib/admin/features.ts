// The Features page's data and words (SPEC.md R143-R143f; ADR 0082): each
// feature being tried out, who can see it, and its chosen testers, from
// GET /api/v1/admin/features. The features are declared in the code, so
// the page only sets who sees them.

/** Who can see a feature. */
export type FeatureAccess = 'off' | 'admins' | 'testers' | 'everyone';

/** A chosen tester: their account's ID, and the name it goes by now. */
export interface Tester {
	id: string;
	name: string;
}

/** A feature as the page shows it. */
export interface FeatureState {
	key: string;
	name: string;
	description: string;
	access: FeatureAccess;
	testers: Tester[];
}

/** The four choices, in order, with what each means. */
export const choices: { access: FeatureAccess; label: string; says: string }[] = [
	{ access: 'off', label: 'Off', says: 'Nobody sees it, admins included.' },
	{ access: 'admins', label: 'Admins', says: 'Only admins see it.' },
	{ access: 'testers', label: 'Chosen testers', says: 'Admins, and the people chosen below.' },
	{ access: 'everyone', label: 'Everyone', says: 'Every listener sees it, signed in or not.' }
];

export const saysOf = (a: FeatureAccess): string => choices.find((c) => c.access === a)?.says ?? '';
export const labelOf = (a: FeatureAccess): string => choices.find((c) => c.access === a)?.label ?? a;
