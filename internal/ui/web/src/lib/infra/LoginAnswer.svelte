<script lang="ts">
	import { Copy, Eye, EyeOff } from '@lucide/svelte';
	import { copyText } from '#lib/copy.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import CommandLine from '#lib/components/CommandLine.svelte';
	import Tip from '#lib/components/Tip.svelte';
	import type { Login } from './kinds.js';

	// How to open what a container runs: where it answers and as whom, each
	// ready to copy, with the password covered until it is asked for.
	let { login }: { login: Login } = $props();

	let seen = $state(false);
	const rows = $derived(
		[
			{ label: t('infra.login.address'), value: `${login.host}:${login.port}` },
			{ label: t('infra.login.user'), value: login.user },
			{ label: t('infra.login.database'), value: login.database },
			{ label: t('Password'), value: login.password, covered: true }
		].filter((r) => r.value)
	);
</script>

<dl class="divide-y rounded-xl border bg-card text-sm">
	{#each rows as r (r.label)}
		<div class="flex min-h-12 items-center gap-3 py-1 pr-1.5 pl-4">
			<dt class="w-24 shrink-0 text-muted-foreground">{r.label}</dt>
			<dd class="flex min-w-0 flex-1 items-center gap-0.5">
				<span class="min-w-0 flex-1 font-mono text-xs [overflow-wrap:anywhere]">{r.covered && !seen ? '••••••••' : r.value}</span>
				{#if r.covered}
					<Tip text={t(seen ? 'Hide' : 'Show')}>
						{#snippet trigger(tip)}
							<Button {...tip} variant="ghost" size="icon-sm" aria-label={t(seen ? 'infra.login.hide' : 'infra.login.show')} onclick={() => (seen = !seen)}>
								{#if seen}<EyeOff />{:else}<Eye />{/if}
							</Button>
						{/snippet}
					</Tip>
				{/if}
				<Tip text={t('Copy')}>
					{#snippet trigger(tip)}
						<Button {...tip} variant="ghost" size="icon-sm" aria-label={t('infra.login.copy', { what: r.label })} onclick={() => copyText(r.value ?? '')}><Copy /></Button>
					{/snippet}
				</Tip>
			</dd>
		</div>
	{/each}
</dl>
<div class="flex flex-col gap-2 text-sm text-muted-foreground">
	<p>{t('infra.login.outside', { name: login.host })}</p>
	<CommandLine command={`capibox container port-forward ${login.host} ${login.port}`} />
</div>
