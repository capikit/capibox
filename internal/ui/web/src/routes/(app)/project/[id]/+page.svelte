<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { toast } from 'svelte-sonner';
	import { ArrowRight, ChevronRight, FolderKanban, Pencil, Trash2 } from '@lucide/svelte';
	import { api, ApiError } from '#lib/api.js';
	import { confirmAction } from '#lib/ask/ask.svelte.js';
	import ActivityLog from '#lib/audit/ActivityLog.svelte';
	import PageHeader from '#lib/components/PageHeader.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import * as Tabs from '#lib/components/ui/tabs/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import StateDot from '#lib/infra/StateDot.svelte';
	import { KINDS, OVERVIEW, pageOf } from '#lib/infra/address.js';
	import { apiPath, ownedElsewhere, tone, type Resource } from '#lib/infra/kinds.js';
	import { statusLine } from '#lib/infra/said.js';
	import { iconOf, labelOf } from '#lib/infra/sections.js';
	import { can, wsPath } from '#lib/session.svelte.js';
	import NameDialog from '#lib/workspace/NameDialog.svelte';
	import { projectPage } from '#lib/workspace/projects.js';
	import { refreshProjects, scope, setScope } from '#lib/workspace/scope.svelte.js';

	// A project: what it is for, what is in it by kind (each opens its page)
	// and what happened to it.
	const id = $derived(page.params.id ?? '');
	const tab = $derived(page.url.searchParams.get('tab') === 'activity' ? 'activity' : 'resources');
	const project = $derived(scope.projects.find((p) => p.id === id));
	let groups = $state<{ kind: string; items: Resource[] }[] | null>(null);
	let missing = $state(false);
	let editing = $state(false);

	const say = (e: unknown) => toast.error(e instanceof ApiError ? e.message : t('error.generic'));

	async function load(of: string) {
		groups = null;
		missing = false;
		await refreshProjects();
		if (of !== id) return;
		const holds = scope.projects.find((p) => p.id === of)?.kinds;
		if (!holds) {
			missing = true;
			return;
		}
		// Inside a project, the panel shows that project.
		setScope(of);
		const only = `?project=${encodeURIComponent(of)}`;
		const found = await Promise.all(
			KINDS.filter((kind) => holds[kind]).map(async (kind) => ({
				kind,
				items: (await api.get<Resource[]>(wsPath(apiPath(kind)) + only)).filter((r) => !ownedElsewhere(r))
			}))
		);
		if (of === id) groups = found.filter((g) => g.items.length);
	}
	$effect(() => {
		load(id);
	});

	async function edit(name: string, description: string) {
		try {
			await api.patch(wsPath(`/projects/${id}`), { name, description });
		} catch (e) {
			say(e);
			throw e; // the dialog stays open, with what was typed
		}
		await refreshProjects();
	}
	async function remove() {
		if (!project) return;
		// The server refuses too, in its own words.
		if (groups?.length) return void toast.error(t('project.delete.body'));
		if (!(await confirmAction({ title: t('confirm.delete', { name: project.name }), action: t('Delete'), destructive: true }))) return;
		try {
			await api.del(wsPath(`/projects/${id}`));
		} catch (e) {
			return say(e);
		}
		await refreshProjects();
		await goto(OVERVIEW);
	}
</script>

<svelte:head><title>{project?.name ?? t('Project')} · capibox</title></svelte:head>

<div class="h-full overflow-y-auto">
	<div class="page-frame">
		{#if missing}
			<PageHeader icon={FolderKanban} section={t('Projects')} back="/settings/workspace#projects" title={t('project.gone')} lead={t('project.gone.body')} />
		{:else if !project}
			<Skeleton class="h-20 max-w-md rounded-lg" />
		{:else}
			<PageHeader icon={FolderKanban} section={t('Projects')} back="/settings/workspace#projects" title={project.name} lead={project.description || undefined} tools={can('edit') ? tools : undefined} />
			{#snippet tools()}
				<Button variant="outline" class="max-sm:h-10" onclick={() => (editing = true)}><Pencil data-icon="inline-start" />{t('Edit')}</Button>
				<Button variant="ghost" size="icon" class="max-sm:size-10" aria-label={t('Delete project')} onclick={remove}><Trash2 /></Button>
			{/snippet}

			<Tabs.Root class="mt-6" value={tab} onValueChange={(v) => goto(projectPage(id) + (v === 'activity' ? '?tab=activity' : ''), { replace: true, reset: false })}>
				<Tabs.List variant="line">
					<Tabs.Trigger value="resources">{t('project.holds')}</Tabs.Trigger>
					<Tabs.Trigger value="activity">{t('Activity')}</Tabs.Trigger>
				</Tabs.List>
				<Tabs.Content value="resources" class="mt-5">
					{#if !groups}
						<div class="flex flex-col gap-3">
							{#each [1, 2, 3] as i (i)}<Skeleton class="h-12 rounded-lg" />{/each}
						</div>
					{:else if !groups.length}
						<Empty.Root class="border border-dashed">
							<Empty.Header>
								<Empty.Title>{t('scope.empty.title', { project: project.name })}</Empty.Title>
								<Empty.Description>{t('project.empty.body')}</Empty.Description>
							</Empty.Header>
							<Empty.Content>
								<Button variant="outline" class="max-sm:h-10" href={OVERVIEW}>{t('infra.overview')}<ArrowRight data-icon="inline-end" /></Button>
							</Empty.Content>
						</Empty.Root>
					{:else}
						<div class="flex flex-col gap-6">
							{#each groups as g (g.kind)}
								{@const Icon = iconOf(g.kind)}
								<section aria-labelledby={`holds-${g.kind}`}>
									<h2 id={`holds-${g.kind}`} class="mb-2 flex items-center gap-2 text-sm font-semibold">
										<Icon class="size-4 text-muted-foreground" />{t(labelOf(g.kind))}
										<span class="font-normal text-muted-foreground tabular-nums">{g.items.length}</span>
									</h2>
									<ul class="divide-y rounded-lg border bg-card">
										{#each g.items as r (r.name)}
											<li>
												<a class="group flex min-h-11 items-center gap-3 px-3 py-2 text-sm hover:bg-muted/40" href={pageOf(r.kind, r.name)}>
													<span class="min-w-0 truncate font-medium">{r.name}</span>
													{#if r.status}
														<span class="min-w-0 truncate text-xs text-muted-foreground"><StateDot tone={tone(r.status)} label={statusLine(r.status)} /></span>
													{/if}
													<ChevronRight class="ms-auto size-4 shrink-0 text-muted-foreground transition-transform group-hover:translate-x-0.5" />
												</a>
											</li>
										{/each}
									</ul>
								</section>
							{/each}
						</div>
					{/if}
				</Tabs.Content>
				<Tabs.Content value="activity" class="mt-5">
					<!-- Asked for when it is opened: what was just done is in it. -->
					{#if tab === 'activity'}<ActivityLog projectId={id} />{/if}
				</Tabs.Content>
			</Tabs.Root>
			<NameDialog bind:open={editing} title={t('Edit project')} action={t('Save')} name={project.name} description={project.description} onsubmit={edit} />
		{/if}
	</div>
</div>
