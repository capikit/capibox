<script lang="ts">
	import { page } from '$app/state';
	import ListPage from '#lib/infra/ListPage.svelte';
</script>

<ListPage list={page.params.kind ?? ''} />
