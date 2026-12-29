<script lang="ts">
	import { parse, stringify } from 'yaml';
	import { FileText, Plus, X } from '@lucide/svelte';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import CodeField from '#lib/code/CodeField.svelte';
	import Tip from '#lib/components/Tip.svelte';
	import { mapRows, rowsToMap, type KindField } from './kinds.js';

	// One field of a resource, edited by its type: text, number, a switch, a
	// choice, a list, pairs of key and value, or YAML for anything nested.
	// undefined is "not set" (the server's default).
	let {
		field,
		value,
		id,
		placeholder = '',
		edit = false,
		onchange
	}: {
		field: KindField;
		value: unknown;
		id: string;
		/** What an empty text or number stands for. */
		placeholder?: string;
		/** It is of something that exists: a value never shown again is typed anew. */
		edit?: boolean;
		onchange: (v: unknown) => void;
	} = $props();

	// The fields that hold a whole file, and how it is written.
	const files: Record<string, string> = { dockerfile: 'dockerfile', recipe: 'yaml' };
	// What a secret or a config holds: each value is a text, often a whole file.
	const whole = $derived(field.name === 'data');
	const valueHint = $derived(t(field.writeOnly && edit ? 'infra.writeOnly.value' : 'Value'));

	// Lists and pairs keep their own rows while typing, so an empty row stays.
	let rows = $state<string[]>([]);
	// tall: a value written in several lines (a whole file, a certificate).
	type Pair = { key: string; value: string; tall?: boolean };
	let pairs = $state<Pair[]>([]);
	let objText = $state('');
	let objError = $state(false);
	let seen: unknown = Symbol();

	$effect(() => {
		if (value === seen) return;
		seen = value;
		// One port is written with no list (port: 8080).
		if (field.type === 'strings') rows = value === undefined || value === null ? [] : (Array.isArray(value) ? value : [value]).map(rowText);
		if (field.type === 'map') pairs = mapRows(value).map((p) => ({ ...p, tall: p.value.includes('\n') }));
		if (field.type === 'object') objText = value === undefined ? '' : stringify(value, { lineWidth: 0 });
	});

	function emit(v: unknown) {
		seen = v;
		onchange(v);
	}

	// An item with more than a text ({volume, path, readOnly}) is one line of
	// YAML in its row.
	const rowText = (v: unknown) => (v !== null && typeof v === 'object' ? stringify(v, { lineWidth: 0, collectionStyle: 'flow' }).trim() : String(v));
	function rowValue(r: string): unknown {
		if (/^\d+$/.test(r) && (field.name === 'ports' || field.name === 'port')) return Number(r);
		if (/^\{.*\}$/.test(r)) {
			try {
				return parse(r);
			} catch {
				/* kept as text */
			}
		}
		return r;
	}

	function setRows(next: string[]) {
		rows = next;
		const clean = next.map((r) => r.trim()).filter(Boolean);
		emit(clean.length ? clean.map(rowValue) : undefined);
	}

	function setPairs(next: Pair[]) {
		pairs = next;
		emit(rowsToMap(next, whole));
	}
	const setPair = (i: number, change: Partial<Pair>) => setPairs(pairs.map((p, j) => (j === i ? { ...p, ...change } : p)));

	/** A box of one line throws away the line ends of what is pasted in it: a
	 *  file or a private key would come out broken. It becomes a taller one. */
	function pasted(e: ClipboardEvent, i: number) {
		const text = e.clipboardData?.getData('text') ?? '';
		if (!text.trimEnd().includes('\n')) return;
		e.preventDefault();
		const at = e.currentTarget as HTMLInputElement;
		const value = at.value.slice(0, at.selectionStart ?? 0) + text + at.value.slice(at.selectionEnd ?? at.value.length);
		setPair(i, { value, tall: true });
	}

	function setObject(text: string) {
		objText = text;
		if (!text.trim()) {
			objError = false;
			emit(undefined);
			return;
		}
		try {
			const v = parse(text);
			objError = false;
			emit(v ?? undefined);
		} catch {
			objError = true;
		}
	}
</script>

{#if field.type === 'bool'}
	<!-- A switch left alone shows what the server does, and putting it back there leaves the field out. -->
	<Switch {id} checked={(value ?? field.default) === true} onCheckedChange={(v) => emit(v === (field.default === true) ? undefined : v)} />
{:else if field.enum?.length}
	<OptionSelect
		{id}
		value={value === undefined ? '' : String(value)}
		options={[{ value: '', label: t('infra.default') }, ...field.enum.map((v) => ({ value: v, label: v }))]}
		onValueChange={(v) => emit(v || undefined)}
	/>
{:else if field.type === 'int' || field.type === 'number'}
	<Input
		{id}
		type="number"
		step={field.type === 'int' ? 1 : 'any'}
		class="max-w-48"
		{placeholder}
		value={value === undefined || value === null ? '' : String(value)}
		oninput={(e) => {
			const s = (e.currentTarget as HTMLInputElement).value;
			emit(s === '' ? undefined : Number(s));
		}}
	/>
{:else if field.type === 'strings'}
	<div class="flex flex-col gap-2">
		{#each rows as row, i (i)}
			<div class="flex items-center gap-2">
				<Input
					id={i === 0 ? id : undefined}
					class="font-mono text-xs"
					value={row}
					aria-label={`${tn(field.label ?? field.name)} ${i + 1}`}
					oninput={(e) => setRows(rows.map((r, j) => (j === i ? (e.currentTarget as HTMLInputElement).value : r)))}
				/>
				<Button variant="ghost" size="icon-sm" aria-label={t('Remove')} onclick={() => setRows(rows.filter((_, j) => j !== i))}>
					<X />
				</Button>
			</div>
		{/each}
		<Button variant="outline" size="sm" class="self-start" onclick={() => (rows = [...rows, ''])}>
			<Plus />{t('Add')}
		</Button>
	</div>
{:else if field.type === 'map'}
	{@const name = tn(field.label ?? field.name)}
	<div class="flex flex-col gap-2">
		{#each pairs as p, i (i)}
			{@const label = `${name}: ${t('Value')} ${i + 1}`}
			<div class={['grid items-center gap-2', p.tall ? 'grid-cols-[minmax(0,1fr)_auto]' : whole ? 'grid-cols-[minmax(0,2fr)_minmax(0,3fr)_auto_auto]' : 'grid-cols-[minmax(0,2fr)_minmax(0,3fr)_auto]']}>
				<Input
					id={i === 0 ? id : undefined}
					class="font-mono text-xs"
					placeholder={t('Key')}
					aria-label={`${name}: ${t('Key')} ${i + 1}`}
					value={p.key}
					oninput={(e) => setPair(i, { key: (e.currentTarget as HTMLInputElement).value })}
				/>
				{#if !p.tall}
					<Input
						class="font-mono text-xs"
						placeholder={valueHint}
						aria-label={label}
						type={field.writeOnly ? 'password' : 'text'}
						autocomplete={field.writeOnly ? 'new-password' : 'off'}
						value={p.value}
						onpaste={(e) => pasted(e, i)}
						oninput={(e) => setPair(i, { value: (e.currentTarget as HTMLInputElement).value })}
					/>
					{#if whole}
						<Tip text={t('infra.value.tall')}>
							{#snippet trigger(tip)}<Button {...tip} variant="ghost" size="icon-sm" aria-label={t('infra.value.tall')} onclick={() => (pairs[i].tall = true)}>
									<FileText />
								</Button>{/snippet}
						</Tip>
					{/if}
				{/if}
				<Button variant="ghost" size="icon-sm" aria-label={t('Remove')} onclick={() => setPairs(pairs.filter((_, j) => j !== i))}>
					<X />
				</Button>
				{#if p.tall && field.writeOnly}
					<!-- Several lines, hidden as a password is. -->
					<Textarea
						class="col-span-2 max-h-60 min-h-24 font-mono text-xs [-webkit-text-security:disc]"
						placeholder={valueHint}
						aria-label={label}
						autocomplete="off"
						spellcheck={false}
						value={p.value}
						oninput={(e) => setPair(i, { value: (e.currentTarget as HTMLTextAreaElement).value })}
					/>
				{:else if p.tall}
					<CodeField class="col-span-2" value={p.value} language="plain" filename={p.key} title={p.key || name} onchange={(value) => setPair(i, { value })} />
				{/if}
			</div>
		{/each}
		<Button variant="outline" size="sm" class="self-start" onclick={() => (pairs = [...pairs, { key: '', value: '' }])}>
			<Plus />{t('Add')}
		</Button>
	</div>
{:else if field.type === 'object'}
	<CodeField class="min-h-28" value={objText} language="yaml" title={field.name} onchange={setObject} />
	{#if objError}<p class="text-xs text-destructive">{t('infra.yaml.invalid')}</p>{/if}
{:else if files[field.name]}
	<CodeField value={value === undefined ? '' : String(value)} language={files[field.name]} title={tn(field.label ?? field.name)} onchange={(v) => emit(v || undefined)} />
{:else}
	<Input
		{id}
		placeholder={field.writeOnly && edit ? t('infra.writeOnly.value') : placeholder}
		type={field.writeOnly ? 'password' : 'text'}
		autocomplete={field.writeOnly ? 'new-password' : 'off'}
		value={value === undefined ? '' : String(value)}
		oninput={(e) => emit((e.currentTarget as HTMLInputElement).value || undefined)}
	/>
{/if}
