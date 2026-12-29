<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { ChevronRight, CircleAlert, LayoutTemplate, Plus } from '@lucide/svelte';
	import { api } from '#lib/api.js';
	import CommandLine from '#lib/components/CommandLine.svelte';
	import Mascot from '#lib/components/Mascot.svelte';
	import PageHeader from '#lib/components/PageHeader.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import { can, wsPath } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { placeName, scope, scopeLabel } from '#lib/workspace/scope.svelte.js';
	import QuotaBar from './QuotaBar.svelte';
	import ResourceDialog from './ResourceDialog.svelte';
	import ServerNotice, { type EngineStatus } from './ServerNotice.svelte';
	import StateDot from './StateDot.svelte';
	import { fail } from './actions.js';
	import { pageOf } from './address.js';
	import { templates } from './choices.js';
	import { isEmpty, tallyOf, type Kind, type Summary, type Tally } from './kinds.js';
	import { statusLine } from './said.js';
	import { helpOf, iconOf, labelOf, overviewIcon, sections } from './sections.js';

	// The first page: what needs attention, then every kind with how many
	// there are and how they are doing; each opens its list. The counts are
	// the server's (GET /infra/summary), the same capibox status prints. With
	// nothing made yet it is the place to begin.
	let summary = $state<Summary | null>(null);
	let status = $state<EngineStatus | null>(null);
	let ticks = $state(0);

	// The project the panel shows. One read from the browser waits for the
	// workspace's projects: it may be gone, and another is chosen then.
	const waits = $derived(!!scope.project && scope.project !== 'none' && !scope.projects.length);
	const ofProject = $derived(scope.project ? `?project=${encodeURIComponent(scope.project)}` : '');

	// Each load has a number: an answer about another project is dropped. One
	// that fails is told at the top of the page (LoadFailed) until another works.
	let loading = 0;
	let busy = false;
	async function load(force = false) {
		if (waits || (busy && !force)) return;
		const seq = ++loading;
		busy = true;
		try {
			const [s, e] = await Promise.all([api.get<Summary>(wsPath('/infra/summary') + ofProject), api.get<EngineStatus>(wsPath('/infra'))]);
			if (seq !== loading) return;
			summary = s;
			status = e;
			ticks++;
		} catch (e) {
			if (seq === loading) throw e;
		} finally {
			if (seq === loading) busy = false;
		}
	}
	onMount(() => {
		const timer = setInterval(() => load(), 4000);
		return () => clearInterval(timer);
	});
	$effect(() => {
		void ofProject;
		if (!waits) load(true);
	});

	const empty = $derived(!!summary && isEmpty(summary, !!scope.project));
	// Starting from a template is offered only where there is one.
	let ready = $state(false);
	$effect(() => {
		if (empty && can('edit')) templates().then((l) => (ready = l.length > 0));
	});
	const wrong = $derived(summary?.failed ?? []);
	const tones = ['ok', 'busy', 'bad', 'off'] as const;
	// What runs shows every state; what only exists (a volume, a secret)
	// shows only what is wrong with it.
	const runs = new Set(['container', 'domain', 'job', 'running']);
	const shown = (k: string) => (runs.has(k) ? tones : (['busy', 'bad'] as const));

	// The groups of the menu, but what runs now stands beside what is used
	// every day, and the rest takes a line each.
	const groups = sections
		.filter((s) => s.key !== 'server')
		.map((s) => (s.key === 'day' ? { ...s, items: [...s.items, 'running'], brief: false } : { ...s, brief: true }));
	const linked =
		'group rounded-lg border bg-card transition-colors hover:border-primary/50 hover:bg-muted/30 focus-visible:outline-2 focus-visible:outline-ring';

	// The form of a new container opens here, and leads to its page.
	let container = $state<Kind | null>(null);
	let dialog = $state({ open: false, template: false });
	async function create(template: boolean) {
		try {
			container ??= (await api.get<Kind[]>(wsPath('/infra/kinds'))).find((k) => k.name === 'container') ?? null;
			dialog = { open: true, template };
		} catch (e) {
			fail(e);
		}
	}
</script>

<svelte:head><title>{t('infra.overview')} · capibox</title></svelte:head>

{#snippet mark(k: string)}
	{@const Icon = iconOf(k)}
	<span class="grid size-8 shrink-0 place-items-center rounded-md bg-muted text-foreground"><Icon class="size-4" /></span>
{/snippet}

{#snippet arrow()}
	<ChevronRight class="ms-auto size-4 shrink-0 text-muted-foreground transition-transform group-hover:translate-x-0.5" />
{/snippet}

{#snippet states(k: string, n: Tally)}
	{#each shown(k) as tn (tn)}
		{#if n[tn]}<StateDot tone={tn} label={t(k === 'running' && tn === 'ok' ? 'infra.count.running' : `infra.count.${tn}`, { n: n[tn] })} />{/if}
	{/each}
{/snippet}

<!-- What is used every day: how many, how they are doing and what it is. -->
{#snippet card(k: string, n: Tally)}
	<a href={pageOf(k)} data-kind={k} aria-label={t('infra.open', { what: t(labelOf(k)) })} class={[linked, 'grid grid-cols-[2rem_minmax(0,1fr)] content-start gap-x-3 gap-y-1.5 p-4']}>
		<!-- The icon has a column of its own; the name, the count and the
		     words share the other one's edge. -->
		{@render mark(k)}
		<div class="flex min-w-0 items-center gap-2"><span class="truncate font-medium">{t(labelOf(k))}</span>{@render arrow()}</div>
		<div class="col-start-2 flex items-center gap-3">
			<span class="text-2xl font-semibold tabular-nums" data-testid="infra-count">{n.total}</span>
			{#if n.total === 0}
				<span class="text-xs text-muted-foreground">{t('infra.none')}</span>
			{:else}
				<span class="flex flex-wrap gap-x-3 gap-y-1">{@render states(k, n)}</span>
			{/if}
		</div>
		<!-- The first sentence says what it is; the list's page says the rest. -->
		<p class="col-start-2 text-xs text-pretty text-muted-foreground">{t(helpOf(k)).split(/(?<=\.)\s/)[0]}</p>
	</a>
{/snippet}

<!-- The others in one line: how many, and whether one is wrong. -->
{#snippet line(k: string, n: Tally)}
	<a href={pageOf(k)} data-kind={k} aria-label={t('infra.open', { what: t(labelOf(k)) })} class={[linked, 'flex items-center gap-3 px-3 py-2.5 max-sm:px-4']}>
		{@render mark(k)}
		<span class="min-w-0 truncate text-sm font-medium">{t(labelOf(k))}</span>
		<span class={['text-sm tabular-nums', n.total ? 'font-semibold' : 'text-muted-foreground']} data-testid="infra-count">{n.total}</span>
		{#if n.bad}<StateDot tone="bad" label={t('infra.count.bad', { n: n.bad })} />{/if}
		{@render arrow()}
	</a>
{/snippet}

<div class="h-full overflow-y-auto">
	<div class="page-frame">
		<PageHeader icon={overviewIcon} section={placeName()} title={t('infra.overview')} lead={empty ? undefined : t('infra.body')} tools={can('edit') && summary && !empty ? tools : undefined} />
		{#snippet tools()}
			<Button onclick={() => create(false)}><Plus data-icon="inline-start" />{t('kind.container.new')}</Button>
		{/snippet}

		<ServerNotice {status} />

		{#if !summary}
			<div class="mt-6 grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
				{#each [1, 2, 3, 4, 5, 6] as i (i)}<Skeleton class="h-32 rounded-lg" />{/each}
			</div>
		{:else if empty}
			<section class="mt-6 grid items-center gap-x-10 gap-y-6 rounded-xl border bg-card p-5 sm:p-8 md:grid-cols-[minmax(0,42rem)_1fr]" aria-labelledby="begin">
				<div class="min-w-0">
					<h2 id="begin" class="font-display text-xl font-semibold tracking-tight text-balance">
						{scope.project ? t('scope.empty.title', { project: scopeLabel() }) : t('infra.begin.title')}
					</h2>
					<p class="mt-2 max-w-prose text-[15px] text-pretty text-muted-foreground">{t('infra.begin.body')}</p>
					{#if can('edit')}
						<div class="mt-6 flex flex-wrap gap-2.5">
							<Button class="max-sm:h-10" onclick={() => create(false)}><Plus data-icon="inline-start" />{t('kind.container.new')}</Button>
							{#if ready}<Button class="max-sm:h-10" variant="outline" onclick={() => create(true)}><LayoutTemplate data-icon="inline-start" />{t('infra.begin.template')}</Button>{/if}
						</div>
						<p class="mt-7 mb-2 text-[13px] text-muted-foreground">{t('infra.begin.command')}</p>
						<CommandLine command="capibox container create site --image nginx:1.27-alpine --port 80" />
					{/if}
				</div>
				<Mascot pose="waving" class="mx-auto w-36 max-md:hidden" />
			</section>
		{:else}
			{#if wrong.length}
				<section class="mt-6 rounded-lg border border-destructive/40 bg-destructive/5 p-4" aria-labelledby="infra-attention">
					<h2 id="infra-attention" class="flex items-center gap-2 text-sm font-semibold">
						<CircleAlert class="size-4 text-destructive" />
						{t('infra.attention', { n: wrong.length })}
					</h2>
					<ul class="mt-2 flex flex-col gap-1 ps-4">
						{#each wrong.slice(0, 8) as r (r.kind + '/' + r.name)}
							<li>
								<a
									href={pageOf(r.kind, r.name)}
									class="flex flex-wrap items-baseline gap-x-2 rounded-md px-2 py-1 text-sm hover:bg-muted/60 pointer-coarse:min-h-10 pointer-coarse:items-center"
								>
									<span class="font-medium">{r.name}</span>
									<span class="text-xs text-muted-foreground">{t(`kind.${r.kind}`)}</span>
									<span class="min-w-0 truncate text-xs text-muted-foreground">{statusLine({ state: 'failed', reason: r.reason, message: r.message })}</span>
								</a>
							</li>
						{/each}
					</ul>
				</section>
			{/if}

			<QuotaBar refresh={ticks} />

			<div class="mt-6 flex flex-col gap-7">
				{#each groups as s (s.key)}
					<section aria-labelledby={`infra-group-${s.key}`}>
						<h2 id={`infra-group-${s.key}`} class="mb-2.5 text-sm font-semibold">{t(s.label)}</h2>
						<div class={['grid gap-3 sm:grid-cols-2', s.brief ? 'xl:grid-cols-4' : 'xl:grid-cols-3']}>
							{#each s.items as k (k)}{@render (s.brief ? line : card)(k, tallyOf(summary, k))}{/each}
						</div>
					</section>
				{/each}
			</div>
		{/if}
	</div>
</div>

{#if container}
	<ResourceDialog bind:open={dialog.open} kind={container} fromTemplate={dialog.template} saved={(name) => goto(pageOf('container', name))} />
{/if}
