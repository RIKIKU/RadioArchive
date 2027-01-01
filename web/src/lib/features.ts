// Features being tried out (SPEC.md R143; ADR 0082). The server decides who
// can see each, on every request; the web app only follows: it leaves out
// what GET /api/v1/account doesn't name as open to this listener.
// docs/features.md says how to put a new feature behind it.

/** The keys of the features being tried out (internal/features: Declared). */
export type FeatureKey = 'speaker';

/** Whether a feature is open to this listener, as the server says on /api/v1/account. */
export const featureOpen = (features: readonly string[] | undefined, key: FeatureKey): boolean => features?.includes(key) === true;
