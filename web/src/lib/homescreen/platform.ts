// Where the page is running (SPEC.md R127; ADR 0071): on an iPhone or iPad,
// in Safari or not, and from the home screen or in a browser tab. Every
// question takes what it reads as an argument (Where), so the rules are
// plain functions; whereNow() reads them from this browser.

export interface Where {
	userAgent: string;
	/** navigator.maxTouchPoints: an iPad asking for desktop sites says "Macintosh" but has touch. */
	maxTouchPoints: number;
	/** Safari's own navigator.standalone: true from the home screen, false in a tab, absent elsewhere. */
	standalone?: boolean;
	/** matchMedia('(display-mode: standalone)'). */
	displayStandalone: boolean;
}

export function whereNow(): Where {
	const nav = navigator as Navigator & { standalone?: boolean };
	let displayStandalone = false;
	try {
		displayStandalone = matchMedia('(display-mode: standalone)').matches;
	} catch {
		// No matchMedia: not standalone.
	}
	return { userAgent: nav.userAgent, maxTouchPoints: nav.maxTouchPoints ?? 0, standalone: nav.standalone, displayStandalone };
}

/**
 * An iPhone, iPad or iPod: iOS or iPadOS, in any browser (every browser
 * there is WebKit). An iPad asks for desktop sites by default and says
 * "Macintosh", so a Mac with touch counts too: Macs have none.
 */
export function appleMobile(w: Where): boolean {
	if (/\b(iPhone|iPad|iPod)\b/.test(w.userAgent)) return true;
	return /\bMacintosh\b/.test(w.userAgent) && w.maxTouchPoints > 1;
}

/**
 * Safari itself on an iPhone or iPad: not another browser's app (Chrome,
 * Firefox, Edge, Opera, Google's app) nor an app's own web view, which
 * doesn't say Safari. Only Safari's Share menu offers Add to Home Screen
 * as the hint describes it.
 */
export function mobileSafari(w: Where): boolean {
	if (!appleMobile(w)) return false;
	if (/\b(CriOS|FxiOS|EdgiOS|OPiOS|OPT|GSA|YaBrowser|DuckDuckGo|Instagram|FBAN|FBAV|Line)\b/.test(w.userAgent)) return false;
	return /\bSafari\//.test(w.userAgent) && /\bVersion\//.test(w.userAgent);
}

/** Running from the home screen (or as an installed app), not in a browser tab. */
export const standalone = (w: Where): boolean => w.standalone === true || w.displayStandalone;
