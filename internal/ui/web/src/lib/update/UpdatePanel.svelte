<script lang="ts">
	import { confirmAction } from '#lib/ask/ask.svelte.js';
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { RefreshCw, ExternalLink, Download, RotateCw } from '@lucide/svelte';
	import { ApiError } from '#lib/api.js';
	import { t, relTime, i18n } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import * as Collapsible from '#lib/components/ui/collapsible/index.js';
	import { notes } from './notes.js';
	import { updates } from './updates.svelte.js';
	import AutoUpdate from './AutoUpdate.svelte';
	import CommandLine from '#lib/components/CommandLine.svelte';

	let root = $state<HTMLElement>();
	onMount(async () => {
		await updates.load();
		// Arriving from the banner: the section loads after navigation, so scroll now.
		if (location.hash === '#updates') root?.scrollIntoView({ block: 'center' });
	});
	const s = $derived(updates.status);
	const clock = (iso: string) => new Date(iso).toLocaleTimeString(i18n.locale, { hour: '2-digit', minute: '2-digit' });

	const r = $derived(updates.restarting);
	// What it lets finish first: runs of jobs, builds and containers that run
	// once, or only what is at hand.
	const what = $derived(!r?.running ? t('update.what.nothing') : r.running === 1 ? t('update.what.run') : t('update.what.runs', { n: r.running }));

	async function restartNow() {
		const ok = await confirmAction({
			title: t('update.now.confirm'),
			body: t('update.now.body', { what }),
			action: t('update.now'),
			destructive: true
		});
		if (!ok) return;
		try {
			await updates.restartNow();
		} catch (e) {
			toast.error(e instanceof ApiError ? e.message : t('error.generic'));
		}
	}

	async function install(version: string) {
		if (!(await confirmAction({ title: t('update.confirm', { version }), action: t('Update') }))) return;
		try {
			await updates.install(version);
		} catch (e) {
			toast.error(e instanceof ApiError ? e.message : t('error.generic'));
		}
	}
</script>

<div class="rounded-xl border bg-card p-4" bind:this={root}>
	{#if r}
		<!-- The server is restarting and lets running work finish first. -->
		<div class="mb-4 flex flex-wrap items-center gap-3 rounded-lg border border-agent/40 bg-agent/5 p-3" role="status">
			<Spinner class="text-agent" />
			<div class="min-w-0 flex-1 text-[13px]">
				{#if r.cut}
					<p class="font-medium">{t('update.restarting.now')}</p>
				{:else}
					<p class="font-medium">{t('update.restarting', { what })}</p>
					{#if r.until}<p class="text-muted-foreground">{t('update.restarting.until', { time: clock(r.until) })}</p>{/if}
				{/if}
			</div>
			{#if !r.cut}
				<Button variant="outline" size="sm" onclick={restartNow}><RotateCw data-icon="inline-start" />{t('update.now')}</Button>
			{/if}
		</div>
	{/if}
	{#if !s}
		<p class="text-sm text-muted-foreground">{t('update.unavailable')}</p>
	{:else}
		<div class="flex flex-wrap items-center gap-x-6 gap-y-2 text-sm">
			<div>
				<div class="text-xs text-muted-foreground">{t('update.installed')}</div>
				<div class="font-mono">{s.current}</div>
			</div>
			{#if s.latest}
				<div>
					<div class="text-xs text-muted-foreground">{t('update.latest')}</div>
					<div class="font-mono">{s.latest.version}</div>
				</div>
			{/if}
			<div class="flex-1"></div>
			{#if !s.disabled}
				<Button variant="ghost" size="sm" disabled={updates.checking} onclick={() => updates.load(true)}>
					{#if updates.checking}<Spinner />{:else}<RefreshCw data-icon="inline-start" />{/if}{t('update.check')}
				</Button>
			{/if}
		</div>

		<p class="mt-3 text-[13px] text-muted-foreground">
			{#if s.disabled}
				{t('update.disabled')}
			{:else if s.error}
				{t('update.error')}
			{:else if s.available}
				{t('update.available', { version: s.latest?.version ?? '' })}
			{:else if s.latest}
				{t('update.upToDate')}
			{/if}
			{#if s.checkedAt}<span> · {t('update.checked', { when: relTime(s.checkedAt) })}</span>{/if}
		</p>
		{#if s.error && !s.disabled}
			<Collapsible.Root class="mt-1">
				<Collapsible.Trigger class="text-[13px] font-medium text-foreground underline-offset-4 hover:underline max-sm:min-h-10">
					{t('update.error.details')}
				</Collapsible.Trigger>
				<Collapsible.Content>
					<p class="mt-1 font-mono text-xs break-words text-muted-foreground">{s.error}</p>
				</Collapsible.Content>
			</Collapsible.Root>
		{/if}

		{#if s.available && s.latest}
			{#if s.latest.notes.trim()}
				<div class="release-notes mt-3 max-h-64 overflow-y-auto rounded-lg bg-muted/50 p-3 text-sm">{@html notes(s.latest.notes)}</div>
			{/if}
			<div class="mt-3 flex flex-wrap items-center gap-2">
				{#if updates.installing}
					<span class="flex items-center gap-2 text-sm"><Spinner />{t('update.installing', { version: updates.installing })}</span>
				{:else if s.canApply}
					<Button onclick={() => install(s.latest!.version)}><Download data-icon="inline-start" />{t('update.install', { version: s.latest.version })}</Button>
				{:else}
					<p class="text-[13px] text-muted-foreground">{t('update.manual')}</p>
					<CommandLine command="capibox local update" />
				{/if}
				<Button variant="link" size="sm" href={s.latest.url} target="_blank" rel="noopener noreferrer">{t('update.notes')}<ExternalLink data-icon="inline-end" /></Button>
			</div>
			{#if s.last && !s.last.ok}
				<div class="mt-3 rounded-lg border border-destructive/40 bg-destructive/5 p-3 text-[13px]" role="alert">
					<p class="font-medium">{t(s.last.rolledBack ? 'update.rolledBack' : 'update.broken', { version: s.last.version, from: s.last.from })}</p>
					{#if s.last.error}<p class="mt-1 font-mono text-xs break-words text-muted-foreground">{s.last.error}</p>{/if}
					<p class="mt-1 text-muted-foreground">{t('update.backupKept')}</p>
				</div>
			{:else if updates.failed}
				<p class="mt-2 text-[13px] text-destructive">{t('update.failed', { version: updates.failed })}</p>
			{/if}
		{/if}
		<AutoUpdate />
	{/if}
</div>
