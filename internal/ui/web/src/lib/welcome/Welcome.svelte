<script lang="ts">
	import { goto } from '$app/navigation';
	import { ArrowLeft, ArrowRight, Box, Globe, LockKeyhole } from '@lucide/svelte';
	import type { Component } from 'svelte';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import StateDot from '#lib/infra/StateDot.svelte';
	import { OVERVIEW } from '#lib/infra/address.js';
	import { session } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { welcome, closeWelcome } from './welcome.svelte.js';

	// A short tour of what capibox does: containers, the domains that lead to
	// them, the same things as files and from a terminal. It ends on the
	// overview, where the first container is made.
	const steps = ['containers', 'domains', 'files', 'terminal'];

	const file = `kind: container
name: site
image: nginx:1.27-alpine
port: 80
---
kind: domain
name: example.com
to: site`;
	const commands = $derived(['capibox login ' + location.origin, 'capibox status', 'capibox container logs site -f']);

	let at = $state(0);
	let nextButton = $state<HTMLElement | null>(null);
	const step = $derived(steps[at]);
	const last = $derived(at === steps.length - 1);
	const firstName = $derived((session.user?.name ?? '').trim().split(/\s+/)[0] ?? '');
	const titleOf = (s: string) => t(`welcome.${s}.title`, { name: firstName });

	$effect(() => {
		// Every opening starts from the beginning.
		if (welcome.open) at = 0;
	});

	const next = () => (at = Math.min(steps.length - 1, at + 1));
	const back = () => (at = Math.max(0, at - 1));

	function keys(e: KeyboardEvent) {
		if (e.key === 'ArrowRight') next();
		else if (e.key === 'ArrowLeft') back();
	}
	function begin() {
		closeWelcome();
		goto(OVERVIEW);
	}
</script>

{#snippet card(Icon: Component, name: string, state: string)}
	<div class="flex items-center gap-2.5 rounded-md border bg-card px-3 py-2 shadow-xs">
		<Icon class="size-4 shrink-0 text-muted-foreground" />
		<span class="min-w-0 flex-1 truncate text-xs font-medium">{name}</span>
		<StateDot tone="ok" label={state} />
	</div>
{/snippet}

{#snippet picture()}
	{#if step === 'containers'}
		<div class="grid gap-2">
			{@render card(Box, t('welcome.pic.site'), t('infra.ready.count', { ready: 2, desired: 2 }))}
			{@render card(Box, t('welcome.pic.shop'), t('infra.ready.count', { ready: 1, desired: 1 }))}
			{@render card(Box, t('welcome.pic.database'), t('infra.ready.count', { ready: 1, desired: 1 }))}
		</div>
	{:else if step === 'domains'}
		<div>
			<div class="flex items-center gap-2 rounded-full border bg-card px-3 py-2 text-xs shadow-xs">
				<LockKeyhole class="size-3.5 shrink-0 text-primary" /><span class="truncate">https://{t('welcome.pic.address')}</span>
			</div>
			<div class="mx-auto h-5 w-px bg-primary"></div>
			{@render card(Globe, t('welcome.pic.address'), t('Ready'))}
			<div class="mx-auto h-5 w-px bg-primary"></div>
			{@render card(Box, t('welcome.pic.shop'), t('infra.ready.count', { ready: 1, desired: 1 }))}
		</div>
	{:else if step === 'files'}
		<div class="rounded-md border bg-card font-mono text-[11px] leading-relaxed shadow-xs">
			<div class="border-b px-3 py-1.5 text-muted-foreground">site.yaml</div>
			<pre class="overflow-hidden px-3 py-2">{file}</pre>
		</div>
	{:else}
		<div class="grid gap-2 rounded-md border bg-card px-3 py-3 font-mono text-[11px] leading-relaxed shadow-xs">
			{#each commands as c (c)}<p class="flex gap-1.5"><span class="text-primary">$</span><span class="min-w-0 wrap-anywhere">{c}</span></p>{/each}
		</div>
	{/if}
{/snippet}

<svelte:window onkeydown={welcome.open ? keys : undefined} />

<Dialog.Root bind:open={() => welcome.open, (v) => (v ? (welcome.open = true) : closeWelcome())}>
	<Dialog.Content
		class="flex max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0 sm:max-w-3xl"
		onOpenAutoFocus={(e) => {
			// Start on "Next", not on "Skip".
			e.preventDefault();
			nextButton?.focus();
		}}
	>
		<div class="grid min-h-0 flex-1 grid-cols-[minmax(0,1fr)] overflow-x-hidden overflow-y-auto md:grid-cols-[17rem_minmax(0,1fr)]">
			<!-- What the step is about, drawn with the panel's own pieces. -->
			<div class="flex min-w-0 items-center border-b bg-muted/40 p-5 pr-12 md:border-r md:border-b-0 md:p-6" aria-hidden="true">
				{#key step}
					<div class="w-full min-w-0 motion-safe:animate-in motion-safe:duration-300 motion-safe:fade-in-0">{@render picture()}</div>
				{/key}
			</div>
			<div class="flex min-w-0 flex-col p-5 md:min-h-80 md:p-7">
				<p class="mb-3 text-xs text-muted-foreground">{t('welcome.count', { n: at + 1, total: steps.length })}</p>
				<Dialog.Title class="font-display text-2xl leading-tight font-semibold tracking-tight text-balance">
					{titleOf(step)}
				</Dialog.Title>
				<Dialog.Description class="mt-3 max-w-prose text-[15px] leading-relaxed text-foreground/80">
					{#each t(`welcome.${step}.body`).split('`') as part, i (i)}{#if i % 2}<code class="font-mono text-[13px] text-foreground">{part}</code>{:else}{part}{/if}{/each}
				</Dialog.Description>
				{#if last}<p class="mt-4 text-sm text-muted-foreground">{t('welcome.again')}</p>{/if}
			</div>
		</div>
		<!-- Three columns, so that the dots stay where they are from step to step;
		     a phone has room for the two buttons, and the count above. -->
		<div class="grid shrink-0 grid-cols-[1fr_auto] items-center gap-3 border-t px-3 py-3 sm:grid-cols-[1fr_auto_1fr] md:px-6">
			<div>
				{#if !last}
					<Button variant="ghost" size="sm" class="px-2 text-muted-foreground pointer-coarse:h-10" onclick={closeWelcome}>{t('Skip the tour')}</Button>
				{/if}
			</div>
			<ol class="flex items-center max-sm:hidden" aria-label={t('Steps of the tour')}>
				{#each steps as s, i (s)}
					<li>
						<button
							type="button"
							class="grid size-6 place-items-center rounded-full outline-none focus-visible:ring-2 focus-visible:ring-ring pointer-coarse:h-10"
							aria-label={titleOf(s)}
							aria-current={i === at ? 'step' : undefined}
							onclick={() => (at = i)}
						>
							<span class="rounded-full transition-all duration-300 motion-reduce:transition-none {i === at ? 'size-3' : 'size-2'} {i <= at ? 'bg-primary' : 'bg-border'}"></span>
						</button>
					</li>
				{/each}
			</ol>
			<div class="flex justify-end gap-2">
				{#if at > 0}
					<Button variant="outline" size="sm" class="pointer-coarse:h-10" aria-label={t('Back')} onclick={back}>
						<ArrowLeft /><span class="max-sm:hidden">{t('Back')}</span>
					</Button>
				{/if}
				<Button size="sm" class="pointer-coarse:h-10" bind:ref={nextButton} onclick={last ? begin : next}>
					{t(last ? 'welcome.begin' : 'Next')}<ArrowRight data-icon="inline-end" />
				</Button>
			</div>
		</div>
	</Dialog.Content>
</Dialog.Root>
