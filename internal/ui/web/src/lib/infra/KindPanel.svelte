<script lang="ts">
	import { t, relTime } from '#lib/i18n/index.svelte.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import * as Item from '#lib/components/ui/item/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import StateDot from './StateDot.svelte';
	import { statusLine } from './said.js';
	import ResourceMenu from './ResourceMenu.svelte';
	import { scope, scopeLabel } from '#lib/workspace/scope.svelte.js';
	import { pageOf } from './address.js';
	import { stateLabel, tone, type Kind, type KindAction, type Resource } from './kinds.js';

	// One kind's resources as a list: the state of each and why, and what can
	// be done to it (the server's catalog says what).
	let {
		kind,
		items,
		reload,
		onedit,
		onaction,
		onlogs,
		onshell,
		onfiles
	}: {
		kind: Kind;
		items: Resource[] | null;
		reload: () => unknown;
		onedit: (r: Resource) => void;
		onaction: (r: Resource, a: KindAction) => void;
		onlogs: (r: Resource) => void;
		onshell: (r: Resource) => void;
		onfiles: (r: Resource) => void;
	} = $props();

	const reason = (r: Resource) => statusLine(r.status);
</script>

{#snippet menu(r: Resource)}
	<ResourceMenu {kind} resource={r} quick deleted={reload} {onedit} {onaction} {onlogs} {onshell} {onfiles} />
{/snippet}

{#if items === null}
	<Skeleton class="h-40 rounded-xl" />
{:else if !items.length}
	<Empty.Root class="border border-dashed">
		<Empty.Header>
			<Empty.Title>{scope.project ? t('scope.empty.title', { project: scopeLabel() }) : t(`kind.${kind.name}.none`)}</Empty.Title>
			<Empty.Description>{t(scope.project ? 'scope.empty.body' : 'infra.kind.empty.body')}</Empty.Description>
		</Empty.Header>
	</Empty.Root>
{:else}
	<Item.Group class="gap-0! rounded-xl border bg-card sm:hidden">
		{#each items as r, i (r.name)}
			{#if i > 0}<Item.Separator class="my-0" />{/if}
			<Item.Root size="sm">
				<Item.Content class="min-w-0">
					<Item.Title class="flex-wrap">
						<a class="touch-area relative wrap-anywhere hover:underline" href={pageOf(kind.name, r.name)}>{r.name}</a>
						<StateDot tone={tone(r.status)} label={t(stateLabel(r))} />
					</Item.Title>
					<Item.Description class="text-xs">{reason(r)}</Item.Description>
					{#if r.meta?.owner}<Badge variant="outline" class="font-normal">{r.meta.owner}</Badge>{/if}
				</Item.Content>
				<Item.Actions class="gap-0">{@render menu(r)}</Item.Actions>
			</Item.Root>
		{/each}
	</Item.Group>
	<div class="hidden overflow-x-auto rounded-xl border bg-card sm:block">
		<Table.Root class="text-[13px]">
			<Table.Header class="list-head">
				<Table.Row>
					<Table.Head class="px-4">{t('Name')}</Table.Head>
					<Table.Head>{t('State')}</Table.Head>
					<Table.Head>{t('Details')}</Table.Head>
					<Table.Head class="hidden md:table-cell">{t('Project')}</Table.Head>
					<Table.Head class="hidden lg:table-cell">{t('Changed')}</Table.Head>
					<Table.Head class="pr-4 text-right"><span class="sr-only">{t('Actions')}</span></Table.Head>
				</Table.Row>
			</Table.Header>
			<Table.Body>
				{#each items as r (r.name)}
					<Table.Row>
						<Table.Cell class="px-4 font-medium">
							<a class="touch-area relative block w-fit max-w-72 wrap-anywhere hover:underline" href={pageOf(kind.name, r.name)}>{r.name}</a>
							{#if r.meta?.owner}<Badge variant="outline" class="font-normal">{r.meta.owner}</Badge>{/if}
						</Table.Cell>
						<Table.Cell>
							<StateDot tone={tone(r.status)} label={t(stateLabel(r))} />
						</Table.Cell>
						<!-- The reason wraps (two lines at most) and takes the room left, so a long
						message never makes the table wider than the page. -->
						<Table.Cell class="w-full min-w-40 whitespace-normal text-muted-foreground">
							<span class="line-clamp-2 [overflow-wrap:anywhere]">{reason(r)}</span>
						</Table.Cell>
						<Table.Cell class="hidden text-muted-foreground md:table-cell">{r.project || '—'}</Table.Cell>
						<Table.Cell class="hidden text-muted-foreground lg:table-cell">
							{r.meta?.updatedAt && !r.meta.updatedAt.startsWith('0001') ? relTime(r.meta.updatedAt) : '—'}
						</Table.Cell>
						<Table.Cell class="pr-4 text-right">{@render menu(r)}</Table.Cell>
					</Table.Row>
				{/each}
			</Table.Body>
		</Table.Root>
	</div>
{/if}
