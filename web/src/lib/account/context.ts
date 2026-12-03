// The page's account (ADR 0009), made by the layout, for the pages that
// show an admin something more: a call's link to its reception (ADR 0073).
// It decides nothing: the admin API checks every request itself.
import { getContext, setContext } from 'svelte';
import type { Account } from './account.svelte.ts';

const key = Symbol('account');

/** The layout hands its account to the pages under it. */
export const provideAccount = (a: Account): Account => setContext(key, a);

/** The layout's account, if there's a layout. */
export const useAccount = (): Account | undefined => getContext<Account | undefined>(key);
