<script lang="ts">
	import { onMount } from 'svelte';
	import { Plus, Zap } from '@lucide/svelte';
	import { api } from '#lib/api.js';
	import PageHeader from '#lib/components/PageHeader.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { can, workspaceName, ws, wsPath } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { ContainerInfo, UsageReport } from '#lib/types.js';
	import { placeName, scope } from '#lib/workspace/scope.svelte.js';
	import ActionDialog from './ActionDialog.svelte';
	import KindPanel from './KindPanel.svelte';
	import LogsDialog from './LogsDialog.svelte';
	import ResourceDialog from './ResourceDialog.svelte';
	import RunningPanel from './RunningPanel.svelte';
	import ServerNotice, { type EngineStatus } from './ServerNotice.svelte';
	import TerminalDialog from './TerminalDialog.svelte';
	import VolumeFilesDialog from './VolumeFilesDialog.svelte';
	import { mayChange } from './access.js';
	import { apiPath, type Kind, type KindAction, type Resource } from './kinds.js';
	import { helpOf, iconOf, labelOf } from './sections.js';

	// One list of the workspace: the resources of a kind (containers,
	// domains, jobs…), or what runs now, whatever made it ("running").
	let { list }: { list: string } = $props();
	const running = $derived(list === 'running');

	let kinds = $state<Kind[]>([]);
	const kind = $derived(kinds.find((k) => k.name === list));

	let status = $state<EngineStatus | null>(null);
	let items = $state<Record<string, Resource[] | null>>({});
	let containers = $state<ContainerInfo[] | null>(null);
	let usage = $state<UsageReport | null>(null);

	let dialog = $state<{ open: boolean; resource: Resource | null }>({ open: false, resource: null });
	let action = $state<{ open: boolean; resource: Resource | null; action: KindAction | null }>({ open: false, resource: null, action: null });
	let logs = $state({ open: false, title: '', path: '', plain: false, job: '' });
	let shell = $state({ open: false, title: '', path: '' });
	let files = $state({ open: false, volume: '' });

	// The project the panel shows. One read from the browser waits for the
	// workspace's projects: it may be gone, and another is chosen then.
	const waits = $derived(!!scope.project && scope.project !== 'none' && !scope.projects.length);
	const ofProject = $derived(scope.project ? `?project=${encodeURIComponent(scope.project)}` : '');

	// Each load has a number: an answer that arrives after another list
	// started loading is dropped, and one load at a time runs. What fails is told
	// at the top of the page (LoadFailed) until an answer comes.
	let loading = 0;
	let busy = false;
	async function load(force = false) {
		if (waits || (busy && !force)) return;
		const seq = ++loading;
		busy = true;
		try {
			status = await api.get<EngineStatus>(wsPath('/infra'));
			if (running) {
				const next = await api.get<ContainerInfo[]>(wsPath('/containers'));
				if (seq === loading) containers = next;
				// Usage is extra: without it the page still works.
				usage = await api.get<UsageReport>(wsPath('/infra/usage')).catch(() => null);
			} else {
				const name = list;
				const next = await api.get<Resource[]>(wsPath(apiPath(name)) + ofProject);
				if (seq === loading) items = { ...items, [name]: next };
			}
		} catch (e) {
			if (seq === loading) throw e;
		} finally {
			if (seq === loading) busy = false;
		}
	}
	onMount(() => {
		api.get<Kind[]>(wsPath('/infra/kinds')).then((k) => (kinds = k));
		const timer = setInterval(() => load(), 4000);
		return () => clearInterval(timer);
	});
	// Another list or another project loads at once.
	let shownOf = '';
	$effect(() => {
		void list;
		if (ofProject !== shownOf) {
			shownOf = ofProject;
			items = {};
		}
		if (!waits) load(true);
	});

	const count = $derived(running ? containers?.length : items[list]?.length);
	// Templates are offered in the form of a new container.
	const ofKind = $derived(
		(kind?.actions ?? []).filter((a) => a.scope === 'kind' && a.name !== 'templates' && (!a.write || can('edit')))
	);
	const canCreate = $derived(!!kind?.create && mayChange(list));
	const titleOf = (r: Resource) => `${list}/${r.name}`;
</script>

<svelte:head><title>{t(labelOf(list))} · capibox</title></svelte:head>

<div class="h-full overflow-y-auto">
	<div class="page-frame">
		<PageHeader
			icon={iconOf(list)}
			section={running ? workspaceName(ws()) : placeName()}
			title={t(labelOf(list))}
			count={count || null}
			lead={t(helpOf(list))}
			tools={canCreate || ofKind.length ? tools : undefined}
		/>
		{#snippet tools()}
			{#if canCreate}
				<Button onclick={() => (dialog = { open: true, resource: null })}><Plus data-icon="inline-start" />{t(`kind.${list}.new`)}</Button>
			{/if}
			{#each ofKind as a (a.name)}
				<Button variant="outline" onclick={() => (action = { open: true, resource: null, action: a })}>
					<Zap data-icon="inline-start" />{t(`infra.action.${a.name}`)}
				</Button>
			{/each}
		{/snippet}

		<ServerNotice {status} runs={running || list === 'container' || list === 'job'} />

		<section class="mt-6 min-w-0" aria-live="polite">
			{#if running}
				<RunningPanel
					{containers}
					{usage}
					onlogs={(title, path) => (logs = { open: true, title, path, plain: false, job: '' })}
					onshell={(title, id) => (shell = { open: true, title, path: `/containers/${encodeURIComponent(id)}/shell` })}
				/>
			{:else if kind}
				{#key list}
					<KindPanel
						{kind}
						items={items[list] ?? null}
						reload={() => load(true)}
						onedit={(r) => (dialog = { open: true, resource: r })}
						onaction={(r, a) => (action = { open: true, resource: r, action: a })}
						onlogs={(r) => (logs = { open: true, title: titleOf(r), path: apiPath(list, r.name) + '/logs', plain: true, job: list === 'job' ? r.name : '' })}
						onshell={(r) => (shell = { open: true, title: titleOf(r), path: apiPath(list, r.name) + '/shell' })}
						onfiles={(r) => (files = { open: true, volume: r.name })}
					/>
				{/key}
			{/if}
		</section>
	</div>
</div>

{#if kind}
	<ResourceDialog bind:open={dialog.open} {kind} resource={dialog.resource} saved={() => load(true)} />
	{#if action.action}
		<ActionDialog bind:open={action.open} {kind} action={action.action} resource={action.resource} done={() => load(true)} />
	{/if}
{/if}
<LogsDialog bind:open={logs.open} title={logs.title} path={logs.path} plain={logs.plain} job={logs.job} />
<TerminalDialog bind:open={shell.open} title={shell.title} path={shell.path} />
<VolumeFilesDialog bind:open={files.open} volume={files.volume} changed={() => load(true)} />
