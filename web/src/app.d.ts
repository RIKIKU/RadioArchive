// See https://svelte.dev/docs/kit/types#app.d.ts
declare global {
	namespace App {
		interface PageState {
			/** The home-screen app's Recent calls, reached from Live by a tab or a swipe: Back returns to Live (ADR 0075). */
			fromLive?: boolean;
		}
	}
}
export {};
