<script lang="ts" module>
	/** What the server says about running containers here (GET /infra). */
	export interface EngineStatus {
		engine: string;
		limitsNote: string;
	}
</script>

<script lang="ts">
	import { CircleAlert } from '@lucide/svelte';
	import { session, ws } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import * as Alert from '#lib/components/ui/alert/index.js';

	// What has to be known before any list: containers do not run on this
	// server, or their limits are not enforced; and, in capibox's own
	// workspace, that it is not one like the others.
	let {
		status,
		runs = true
	}: {
		status: EngineStatus | null;
		/** The page shows things that run: the limits matter there. */
		runs?: boolean;
	} = $props();
</script>

{#if status && !status.engine}
	<Alert.Root class="mt-6">
		<CircleAlert />
		<Alert.Title>{t('infra.unavailable.title')}</Alert.Title>
		<Alert.Description>{t(session.paused ? 'infra.unavailable.paused' : 'infra.unavailable.body')}</Alert.Description>
	</Alert.Root>
{:else if runs && status?.limitsNote}
	<Alert.Root class="mt-6">
		<CircleAlert />
		<Alert.Title>{t('infra.limits.title')}</Alert.Title>
		<!-- The server's known notes have translations keyed by their text. -->
		<Alert.Description>{t(status.limitsNote)}</Alert.Description>
	</Alert.Root>
{/if}
{#if ws()?.system}
	<p class="mt-6 rounded-md border border-agent/40 bg-agent-soft px-3 py-2 text-sm">{t('ws.system.note')}</p>
{/if}
