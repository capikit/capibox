<script lang="ts">
	import { untrack } from 'svelte';
	import Tip from '#lib/components/Tip.svelte';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import { Bot, Download, FilePen, FolderTree, KeyRound, LogIn, Play, Plus, RotateCw, Server, Square, Terminal, Trash2, Users } from '@lucide/svelte';
	import { api, ApiError } from '#lib/api.js';
	import { wsPath } from '#lib/session.svelte.js';
	import { t, i18n } from '#lib/i18n/index.svelte.js';
	import type { AuditEvent } from '#lib/types.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as ToggleGroup from '#lib/components/ui/toggle-group/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import { isKind, pageOf } from '#lib/infra/address.js';
	import { facts, what, who } from './words.js';

	// The audit trail of a project (or of the whole workspace when projectId is
	// empty): who made, changed or deleted what, and what capibox did by itself.
	// With server, what happened to the server: sign-ins, accounts, invites,
	// backups, updates.
	let { projectId = '', server = false }: { projectId?: string; server?: boolean } = $props();

	type Filter = { label: string; action?: string; actor?: string };
	const ofWorkspace: Record<string, Filter> = {
		all: { label: 'All' },
		resources: { label: 'audit.filter.resources', action: 'infra.,image.' },
		people: { label: 'audit.filter.people', action: 'project.,member.,workspace.' },
		agents: { label: 'audit.filter.agents', actor: 'agent' }
	};
	const ofServer: Record<string, Filter> = {
		all: { label: 'All' },
		signins: { label: 'Sign-ins', action: 'auth.' },
		accounts: { label: 'Accounts', action: 'user.,invite.,apikey.,oauth.,workspace.' },
		changes: { label: 'Changes', action: 'instance.' }
	};
	const filters = $derived(server ? ofServer : ofWorkspace);
	let filter = $state('all');
	let events = $state<AuditEvent[] | null>(null);
	let more = $state(false);
	let failed = $state('');
	const PAGE = 50;

	const base = $derived(server ? '/audit' : wsPath(projectId ? `/projects/${projectId}/activity` : '/audit'));
	function query(extra: Record<string, string> = {}): string {
		const { action, actor } = filters[filter];
		return new URLSearchParams({ ...(action ? { action } : {}), ...(actor ? { actor } : {}), ...extra }).toString();
	}
	// The last one asked for wins: a slow answer never replaces a newer one.
	let asked = 0;
	async function load(append = false) {
		const mine = ++asked;
		failed = '';
		const extra: Record<string, string> = { limit: String(PAGE) };
		if (append && events?.length) extra.before = events[events.length - 1].createdAt;
		try {
			const list = await api.get<AuditEvent[]>(`${base}?${query(extra)}`);
			if (mine !== asked) return;
			events = append ? [...(events ?? []), ...list] : list;
			more = list.length === PAGE;
		} catch (e) {
			if (mine === asked) failed = e instanceof ApiError ? e.message : t('error.generic');
		}
	}
	$effect(() => {
		void base;
		void filter;
		events = null;
		untrack(() => load());
	});

	const csvHref = $derived(`/api/v1${base}?${query({ format: 'csv' })}`);

	function icon(e: AuditEvent) {
		const last = e.action.split('.').at(-1) ?? '';
		if (/^(deleted?|removed?)$/.test(last)) return Trash2;
		if (e.actor === 'agent') return Bot;
		if (/^(exec|shell)$/.test(last)) return Terminal;
		if (/^(restart(ed)?|replaced|rolled-back|rollback|refresh)$/.test(last)) return RotateCw;
		if (/^(run|start(ed)?|resume)$/.test(last)) return Play;
		if (/^(stop(ped)?|pause)$/.test(last)) return Square;
		if (e.action.startsWith('project.')) return FolderTree;
		if (/^(apikey|oauth)\.|^infra\..+\.login$/.test(e.action)) return KeyRound;
		if (/^(member|workspace|user|invite)\./.test(e.action)) return Users;
		if (e.action.startsWith('auth.')) return LogIn;
		if (e.action.startsWith('instance.')) return Server;
		return /^created?$/.test(last) ? Plus : FilePen;
	}
	/** The page of what was made or changed; it may be gone by now. */
	function page(e: AuditEvent): string | undefined {
		const m = /^infra\.([a-z]+)\.(created|updated)$/.exec(e.action);
		return m && isKind(m[1]) && e.targetName ? pageOf(m[1], e.targetName) : undefined;
	}
	function day(iso: string): string {
		return new Date(iso).toLocaleDateString(i18n.locale, {
			weekday: 'long',
			day: 'numeric',
			month: 'long'
		});
	}
	function time(iso: string): string {
		return new Date(iso).toLocaleTimeString(i18n.locale, { hour: '2-digit', minute: '2-digit' });
	}
	const groups = $derived.by(() => {
		const out: { day: string; items: AuditEvent[] }[] = [];
		for (const e of events ?? []) {
			const d = day(e.createdAt);
			if (out.at(-1)?.day !== d) out.push({ day: d, items: [] });
			out.at(-1)!.items.push(e);
		}
		return out;
	});
</script>

<div class="flex flex-wrap items-center gap-3">
	<OptionSelect
		class="sm:hidden data-[size=default]:h-10"
		bind:value={filter}
		options={Object.entries(filters).map(([value, f]) => ({ value, label: t(f.label) }))}
		aria-label={t('Filter activity')}
	/>
	<ToggleGroup.Root
		class="max-sm:hidden"
		type="single"
		variant="outline"
		size="sm"
		bind:value={() => filter, (v) => v && (filter = v)}
		aria-label={t('Filter activity')}
	>
		{#each Object.entries(filters) as [value, f] (value)}
			<ToggleGroup.Item {value}>{t(f.label)}</ToggleGroup.Item>
		{/each}
	</ToggleGroup.Root>
	<div class="flex-1"></div>
	<Button variant="outline" size="sm" href={csvHref} download>
		<Download data-icon="inline-start" />{t('Export CSV')}
	</Button>
</div>

{#if failed}
	<p class="mt-6 text-sm text-destructive">{failed}</p>
{:else if !events}
	<div class="mt-6 flex flex-col gap-3">
		{#each [1, 2, 3, 4] as _}<Skeleton class="h-12 rounded-lg" />{/each}
	</div>
{:else if !events.length}
	<Empty.Root class="mt-6 border border-dashed">
		<Empty.Header>
			<Empty.Title>{t('audit.empty.title')}</Empty.Title>
			<Empty.Description>{t('audit.empty.body')}</Empty.Description>
		</Empty.Header>
	</Empty.Root>
{:else}
	{#each groups as g (g.day)}
		<h3 class="mt-6 mb-2 text-xs font-medium text-muted-foreground first-letter:uppercase">
			{g.day}
		</h3>
		<ol class="divide-y rounded-lg border bg-card">
			{#each g.items as e (e.id)}
				{@const Icon = icon(e)}
				{@const extra = server && e.ip ? [...facts(e), t('activity.from', { ip: e.ip })] : facts(e)}
				<li class="flex gap-3 px-3 py-2.5">
					<span
						class="mt-0.5 grid size-7 shrink-0 place-items-center rounded-md bg-muted text-muted-foreground data-[actor=agent]:bg-primary/10 data-[actor=agent]:text-primary"
						data-actor={e.actor}
					>
						<Icon class="size-4" />
					</span>
					<div class="min-w-0 flex-1">
						<p class="text-sm">
							<span class="font-medium">{who(e)}</span>
							<span class="text-muted-foreground">{what(e.action)}</span>
							{#if page(e)}
								<a class="font-medium wrap-anywhere hover:underline" href={page(e)}>{e.targetName}</a>
							{:else if e.action !== `infra.${e.target}.prune`}
								<!-- Cleaning up is done to the kind, not to one of them. -->
								<span class="font-medium wrap-anywhere">{e.targetName || e.target}</span>
							{/if}
						</p>
						{#if extra.length}
							<Tip text={extra.join('\n')}>
								{#snippet trigger(tip)}<p
										class="mt-0.5 font-mono text-xs [overflow-wrap:anywhere] text-muted-foreground sm:truncate"
										{...tip}
									>
										{extra.join('  ·  ')}
									</p>{/snippet}
							</Tip>
						{/if}
					</div>
					<div class="shrink-0 text-right text-xs text-muted-foreground tabular-nums">
						<Tip text={new Date(e.createdAt).toLocaleString(i18n.locale)}>
							{#snippet trigger(tip)}<time datetime={e.createdAt} {...tip}>
									{time(e.createdAt)}
								</time>{/snippet}
						</Tip>
						{#if e.via && e.via !== 'ui'}
							<span class="block">{t('via.' + e.via)}</span>
						{/if}
					</div>
				</li>
			{/each}
		</ol>
	{/each}
	{#if more}
		<div class="mt-4 flex justify-center">
			<Button variant="ghost" size="sm" onclick={() => load(true)}>{t('Load more')}</Button>
		</div>
	{/if}
{/if}
