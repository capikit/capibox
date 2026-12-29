<script lang="ts">
	import './layout.css';
	import favicon from '#lib/assets/favicon.svg';
	import { ModeWatcher } from 'mode-watcher';
	import { Toaster } from '#lib/components/ui/sonner/index.js';
	import { i18n } from '#lib/i18n/index.svelte.js';
	import { onMount } from 'svelte';
	import { onNavigate } from '$app/navigation';
	import { pageFade } from '#lib/motion.js';
	import * as Tooltip from '#lib/components/ui/tooltip/index.js';
	import CookieNotice from '#lib/legal/CookieNotice.svelte';
	let { children } = $props();
	onNavigate(pageFade);
	// The app started, so a later stale-build failure may reload again (see hooks.client.ts).
	onMount(() => setTimeout(() => sessionStorage.removeItem('capibox.reloaded'), 5000));
	$effect(() => {
		document.documentElement.lang = i18n.locale;
	});
</script>

<svelte:head>
	<link rel="icon" href={favicon} />
</svelte:head>

<ModeWatcher defaultMode="dark" />
<Toaster position="bottom-center" />
<!-- A window that opens or closes moves the focus by itself: only the
     keyboard's focus shows what a button is for. -->
<Tooltip.Provider delayDuration={300} ignoreNonKeyboardFocus>
	{@render children()}
</Tooltip.Provider>
<CookieNotice />
