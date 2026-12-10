<script lang="ts">
	// Passkeys (SPEC.md R137; issue #252, ADR 0079): beside PagerArchive,
	// the shared sign-in's optional passkeys, added and removed on
	// Authentik's own pages, with PagerArchive's Profile's words and look.
	// Reached from the account menu; adding one comes back here.
	import { page } from '$app/state';
	import { useAccount } from '#lib/account/context.ts';

	const acct = useAccount();
	const signIn = $derived(`/auth/signin?return=${encodeURIComponent(page.url.pathname)}`);
</script>

<svelte:head><title>Passkeys · RadioArchive</title></svelte:head>

<h1>Passkeys</h1>
{#if acct?.mode === 'unavailable'}
	<p class="error" role="alert">Couldn't reach the server just now. Try again in a minute.</p>
{:else if acct && acct.mode !== 'loading'}
	{#if !acct.who}
		<p>Sign in to add a passkey.</p>
		<p><a class="button" href={signIn}>Sign in</a></p>
	{:else if acct.passkeys}
		<div class="passkeys">
			<p class="help">
				Sign in with your fingerprint, face, phone or security key instead of typing your password. It's optional: your password keeps
				working, and "Forgot password" still gets you back in if you lose a passkey.
			</p>
			<div class="actions">
				<!-- The server's own hop (/passkeys/add), signing in and then
				     opening the setup flow: a full page load, not the app's router. -->
				<a class="button secondary" href={acct.passkeys.add} data-sveltekit-reload>Add a passkey</a>
				<a class="button secondary" href={acct.passkeys.manage}>See or remove your passkeys</a>
			</div>
			<p class="help">On the sign-in page, choose the email field: your browser offers your passkey there.</p>
		</div>
	{:else}
		<p class="help">Passkeys aren't available here. Sign in with your password.</p>
	{/if}
{/if}

<style>
	/* PagerArchive's Profile section's look. */
	.passkeys {
		max-width: var(--measure);
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-sm);
		margin: var(--space-sm) 0;
	}
	.help {
		color: var(--muted);
		font-size: var(--text-md);
		margin: var(--space-xs) 0;
	}
	.error {
		padding: var(--space-sm) 0;
	}
</style>
