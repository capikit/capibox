<script lang="ts" module>
	// The logos of the products a template makes, from simple-icons (CC0),
	// imported one by one so that the bundle carries only these.
	import { siMariadb, siMysql, siPostgresql, siRedis, siWordpress } from 'simple-icons';

	const logos: Record<string, { title: string; path: string; hex: string }> = {
		mariadb: siMariadb,
		mysql: siMysql,
		postgresql: siPostgresql,
		redis: siRedis,
		wordpress: siWordpress
	};
</script>

<script lang="ts">
	import { Box } from '@lucide/svelte';

	// The mark of a product by the slug its template gives, or a box.
	let { brand = '', class: cls = '' }: { brand?: string; class?: string } = $props();
	const logo = $derived(logos[brand]);
</script>

{#if logo}
	<!-- The logos fill their square edge to edge; the wider view box gives them
	     the same margin as the line icons beside them. -->
	<svg viewBox="-2 -2 28 28" class="logo {cls}" style:--logo="#{logo.hex}" aria-hidden="true" data-brand={logo.title}>
		<path d={logo.path} />
	</svg>
{:else}
	<Box class="text-muted-foreground {cls}" />
{/if}

<style>
	/* The product's own colour, with its lightness kept where it reads on the
	   theme's background: some logos are black, others almost white. */
	.logo {
		fill: currentColor;
		fill: oklch(from var(--logo) clamp(0.35, l, 0.6) c h);
	}
	:global(.dark) .logo {
		fill: oklch(from var(--logo) clamp(0.68, l, 0.88) c h);
	}
</style>
