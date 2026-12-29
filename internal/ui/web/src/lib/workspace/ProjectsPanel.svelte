<script lang="ts">
	// The workspace's projects, each leading to its page, and a new one.
	import { ChevronRight, Plus } from '@lucide/svelte';
	import { can } from '#lib/session.svelte.js';
	import { t, n } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { newProject, projectPage } from './projects.js';
	import { scope } from './scope.svelte.js';
</script>

{#if scope.projects.length}
	<ul class="mb-4 divide-y rounded-xl border bg-card">
		{#each scope.projects as p (p.id)}
			<li>
				<a class="group flex min-h-12 items-center gap-3 px-4 py-2.5 hover:bg-muted/40" href={projectPage(p.id)}>
					<span class="min-w-0 flex-1">
						<span class="block truncate text-sm font-medium">{p.name}</span>
						{#if p.description}<span class="block truncate text-xs text-muted-foreground">{p.description}</span>{/if}
					</span>
					<span class="shrink-0 text-xs text-muted-foreground tabular-nums">
						{t(p.infra === 1 ? 'project.count.one' : 'project.count', { n: n(p.infra ?? 0) })}
					</span>
					<ChevronRight class="size-4 shrink-0 text-muted-foreground transition-transform group-hover:translate-x-0.5" />
				</a>
			</li>
		{/each}
	</ul>
{/if}
{#if can('edit')}
	<Button variant="outline" class="max-sm:h-10" onclick={newProject}><Plus data-icon="inline-start" />{t('New project')}</Button>
{:else if !scope.projects.length}
	<p class="text-sm text-muted-foreground">{t('project.none')}</p>
{/if}
