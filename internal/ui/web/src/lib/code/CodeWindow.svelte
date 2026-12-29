<script lang="ts">
	import { ChevronRight, CircleAlert, TriangleAlert, Search, Check, Menu, X } from '@lucide/svelte';
	import * as Menubar from '#lib/components/ui/menubar/index.js';
	import * as Command from '#lib/components/ui/command/index.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import { toast } from 'svelte-sonner';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import { MediaQuery } from 'svelte/reactivity';
	import { untrack } from 'svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Kbd } from '#lib/components/ui/kbd/index.js';
	import { copyText } from '#lib/copy.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { cn } from '#lib/utils.js';
	import CodeEditor, { type EditorCommand, type Problem } from './CodeEditor.svelte';
	import { COMMANDS, MENUS, type Command as Cmd } from './commands.js';
	import { LANGUAGES, language as langOf, type Indent } from './languages.js';

	// The code window: one text with the room of the whole screen. Menus and
	// the file's name on top, what the checks found below, and a status bar at
	// the bottom.
	let {
		open = $bindable(false),
		title,
		value,
		language,
		filename,
		readonly = false,
		onchange
	}: {
		open?: boolean;
		title: string;
		value: string;
		language: string;
		/** The file's own name, when the text is a file (it also names the download). */
		filename?: string;
		readonly?: boolean;
		onchange: (v: string) => void;
	} = $props();

	const KEY = 'capibox.code';
	const saved = (() => {
		try {
			return JSON.parse(localStorage.getItem(KEY) ?? '{}');
		} catch {
			return {};
		}
	})();
	const SIZE = 13.5;
	let size = $state<number>(saved.size ?? SIZE);
	// On a phone long lines wrap unless the person chose otherwise: the screen
	// shows too few characters to read code that runs off its edge.
	const narrow = typeof matchMedia !== 'undefined' && matchMedia('(max-width: 639px)').matches;
	let wrap = $state<boolean>(saved.wrap ?? narrow);
	let bottom = $state<boolean>(saved.bottom ?? true);
	let minimap = $state<boolean>(saved.minimap ?? true);
	let whitespace = $state<boolean>(saved.whitespace ?? false);
	let guides = $state<boolean>(saved.guides ?? true);
	$effect(() => localStorage.setItem(KEY, JSON.stringify({ size, wrap, bottom, minimap, whitespace, guides })));

	// Text with no language of its own (a file's content) can be read as any of them.
	let picked = $state('');
	const lang = $derived(language === 'plain' && picked ? picked : language);
	const info = $derived(langOf(lang));
	let indent = $state<Indent | undefined>();
	const how = $derived(indent ?? info.indent);
	const file = $derived(filename?.split('/').pop() || info.file);
	// What the window opened with, for "Discard changes".
	const original = untrack(() => value);
	let problems = $state<Problem[]>([]);
	let palette = $state(false);
	let shortcuts = $state(false);
	let picker: HTMLInputElement;

	// The minimap needs room beside the text; narrow screens go without it.
	const roomy = new MediaQuery('min-width: 768px');
	let editor = $state<ReturnType<typeof CodeEditor>>();
	let cursor = $state({ line: 1, col: 1, selected: 0, lines: 1 });

	const toggles = $derived<Record<string, boolean>>({ wrap, minimap, whitespace, guides, bottom });
	const usable = (c: Cmd) => !(c.edits && readonly);
	async function exec(id: Cmd['id']) {
		switch (id) {
			case 'open': picker.click(); break;
			case 'download': {
				const a = document.createElement('a');
				a.href = URL.createObjectURL(new Blob([editor?.text() ?? value], { type: 'text/plain' }));
				a.download = file;
				a.click();
				URL.revokeObjectURL(a.href);
				break;
			}
			case 'copyAll':
				await copyText(editor?.text() ?? value);
				break;
			case 'discard': editor?.replace(original); break;
			case 'close': open = false; break;
			case 'palette': palette = true; break;
			case 'shortcuts': shortcuts = true; break;
			case 'wrap': wrap = !wrap; break;
			case 'minimap': minimap = !minimap; break;
			case 'whitespace': whitespace = !whitespace; break;
			case 'guides': guides = !guides; break;
			case 'bottom': bottom = !bottom; break;
			case 'larger': size = Math.min(22, size + 1); break;
			case 'smaller': size = Math.max(10, size - 1); break;
			case 'resetSize': size = SIZE; break;
			default:
				if (editor?.run(id as EditorCommand) === false && id === 'format') toast.error(t('code.format.failed'));
		}
	}
	async function openFile(e: Event) {
		const input = e.currentTarget as HTMLInputElement;
		const f = input.files?.[0];
		input.value = '';
		if (!f) return;
		if (f.size > 1024 * 1024) return void toast.error(t('code.open.tooBig'));
		editor?.replace(await f.text());
	}
	// Opened from the palette or a menu, the command runs once that has closed
	// and given the focus back.
	const later = (id: Cmd['id']) => setTimeout(() => exec(id), 60);

	const errors = $derived(problems.filter((p) => p.severity === 'error').length);
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="flex h-[92dvh] max-w-[min(1400px,97vw)] flex-col gap-0 overflow-hidden p-0 sm:max-w-[min(1400px,97vw)] max-sm:h-dvh max-sm:max-h-dvh max-sm:max-w-full max-sm:rounded-none max-sm:ring-0" showCloseButton={false}>
		<Dialog.Header class="sr-only">
			<Dialog.Title>{title}</Dialog.Title>
			<Dialog.Description>{t('code.editor.help')}</Dialog.Description>
		</Dialog.Header>

		<input bind:this={picker} type="file" class="hidden" onchange={openFile} tabindex="-1" aria-hidden="true" />
		<!-- Menus, the file's name and what is used most. -->
		<div class="flex h-11 min-w-0 shrink-0 items-center gap-1 border-b bg-muted/40 pr-2 pl-1">
			<!-- A phone has no room for the menu bar: the same menus open from one button. -->
			<DropdownMenu.Root>
				<DropdownMenu.Trigger>
					{#snippet child({ props })}
						<Button {...props} variant="ghost" size="sm" class="gap-2 max-sm:h-10 sm:hidden"><Menu />{t('Menu')}</Button>
					{/snippet}
				</DropdownMenu.Trigger>
				<DropdownMenu.Content align="start" class="min-w-52">
					{#each MENUS as m (m.id)}
						<DropdownMenu.Sub>
							<DropdownMenu.SubTrigger>{t(m.label)}</DropdownMenu.SubTrigger>
							<DropdownMenu.SubContent class="min-w-56">
								<!-- The minimap needs a wide screen: not offered here. -->
								{#each COMMANDS.filter((c) => c.menu === m.id && c.id !== 'minimap') as c, i (c.id)}
									{#if c.sep && i > 0}<DropdownMenu.Separator />{/if}
									{#if c.toggle}
										<DropdownMenu.CheckboxItem checked={toggles[c.id]} onCheckedChange={() => exec(c.id)}>{t(c.label)}</DropdownMenu.CheckboxItem>
									{:else}
										<DropdownMenu.Item disabled={!usable(c)} onSelect={() => later(c.id)}>{t(c.label)}</DropdownMenu.Item>
									{/if}
								{/each}
							</DropdownMenu.SubContent>
						</DropdownMenu.Sub>
					{/each}
				</DropdownMenu.Content>
			</DropdownMenu.Root>
			<Menubar.Root class="h-8 border-0 bg-transparent p-0 shadow-none max-sm:hidden">
				{#each MENUS as m (m.id)}
					<Menubar.Menu>
						<Menubar.Trigger class="px-2 text-[13px] font-normal">{t(m.label)}</Menubar.Trigger>
						<Menubar.Content class="min-w-60">
							{#each COMMANDS.filter((c) => c.menu === m.id) as c, i (c.id)}
								{#if c.sep && i > 0}<Menubar.Separator />{/if}
								{#if c.toggle}
									<Menubar.CheckboxItem checked={toggles[c.id]} onCheckedChange={() => exec(c.id)}>{t(c.label)}</Menubar.CheckboxItem>
								{:else}
									<Menubar.Item disabled={!usable(c)} onSelect={() => later(c.id)}>
										{t(c.label)}{#if c.keys}<Menubar.Shortcut>{c.keys}</Menubar.Shortcut>{/if}
									</Menubar.Item>
								{/if}
							{/each}
						</Menubar.Content>
					</Menubar.Menu>
				{/each}
			</Menubar.Root>
			<div class="ml-1 hidden h-full items-center gap-2 border-x bg-background px-3.5 font-mono text-[12.5px] sm:flex">
				<span class="size-2 rounded-full bg-ring" aria-hidden="true"></span>
				{file}
			</div>
			<span class="hidden truncate px-2 text-xs text-muted-foreground lg:block">{title}</span>
			<div class="ml-auto flex items-center gap-1">
				<Button variant="outline" size="sm" class="hidden gap-2 text-muted-foreground md:flex" onclick={() => (palette = true)}>
					<Search />{t('Commands')}<Kbd>F1</Kbd>
				</Button>
				<Button variant="outline" size="sm" class="max-sm:hidden" onclick={() => (open = false)}>{t('Close')}</Button>
				<Button variant="ghost" size="icon-sm" class="size-10 sm:hidden" onclick={() => (open = false)} aria-label={t('Close')}><X /></Button>
			</div>
		</div>

		<div class="min-h-0 flex-1">
			{#if open}
				<CodeEditor
					bind:this={editor}
					{value}
					language={lang}
					{readonly}
					{wrap}
					{indent}
					{whitespace}
					{guides}
					minimap={minimap && roomy.current}
					onproblems={(l) => (problems = l)}
					onpalette={() => (palette = true)}
					class="h-full rounded-none border-0 shadow-none! [&_.cm-editor]:h-full"
					style="font-size: {size}px"
					{onchange}
					oncursor={(c) => (cursor = c)}
				/>
			{/if}
		</div>

		{#if bottom && problems.length}
			<section class="flex max-h-[34%] shrink-0 flex-col border-t" aria-label={t('Problems')}>
				<h3 class="shrink-0 border-b bg-muted/40 px-3.5 py-1.5 text-xs font-medium">
					{t('Problems')}<span class="ml-1.5 text-muted-foreground tabular-nums">{problems.length}</span>
				</h3>
				<div class="min-h-0 flex-1 overflow-auto p-2 text-xs">
					{#each problems as p, i (i)}
						<button class="flex w-full items-start gap-2 rounded-md p-1.5 text-left hover:bg-accent pointer-coarse:min-h-10" onclick={() => editor?.goto(p.line)}>
							{#if p.severity === 'error'}<CircleAlert class="mt-0.5 size-3.5 shrink-0 text-destructive" />{:else}<TriangleAlert class="mt-0.5 size-3.5 shrink-0 text-warning" />{/if}
							<span class="min-w-0 flex-1 font-mono break-words whitespace-pre-wrap">{p.message}</span>
							<span class="flex shrink-0 items-center text-muted-foreground">{t('Line {n}', { n: p.line })}<ChevronRight class="size-3.5" /></span>
						</button>
					{/each}
				</div>
			</section>
		{/if}

		<!-- Status bar: where the cursor is, what is wrong, and how the text is written. -->
		<div class="flex h-7 shrink-0 items-center gap-1 border-t bg-muted/40 px-1.5 text-xs text-muted-foreground tabular-nums">
			<button class="rounded px-1.5 py-0.5 hover:bg-accent hover:text-accent-foreground" onclick={() => exec('gotoLine')}>
				{t('Line {line}, column {col}', { line: cursor.line, col: cursor.col })}
			</button>
			{#if cursor.selected}<span class="px-1.5">{t('{n} selected', { n: cursor.selected })}</span>{/if}
			<button
				class="flex items-center gap-1 rounded px-1.5 py-0.5 hover:bg-accent hover:text-accent-foreground"
				onclick={() => (bottom = !bottom)}
				aria-label={t('Problems')}
				aria-pressed={bottom}
			>
				<CircleAlert class={cn('size-3.5', errors && 'text-destructive')} />{errors}
				<TriangleAlert class="ml-1 size-3.5" />{problems.length - errors}
			</button>
			<span class="hidden px-1.5 sm:inline">{t(cursor.lines === 1 ? '1 line' : '{n} lines', { n: cursor.lines })}</span>
			<span class="ml-auto hidden px-1.5 sm:inline">{readonly ? t('Read only') : t('code.kept')}</span>
			<DropdownMenu.Root>
				<DropdownMenu.Trigger class="rounded px-1.5 py-0.5 hover:bg-accent hover:text-accent-foreground max-sm:ml-auto">
					{how === 'tab' ? 'Tab' : t(how === '4' ? '4 spaces' : '2 spaces')}
				</DropdownMenu.Trigger>
				<DropdownMenu.Content align="end">
					<DropdownMenu.RadioGroup value={how} onValueChange={(v) => (indent = v as Indent)}>
						<DropdownMenu.RadioItem value="2">{t('2 spaces')}</DropdownMenu.RadioItem>
						<DropdownMenu.RadioItem value="4">{t('4 spaces')}</DropdownMenu.RadioItem>
						<DropdownMenu.RadioItem value="tab">Tab</DropdownMenu.RadioItem>
					</DropdownMenu.RadioGroup>
				</DropdownMenu.Content>
			</DropdownMenu.Root>
			{#if language === 'plain'}
				<DropdownMenu.Root>
					<DropdownMenu.Trigger class="rounded px-1.5 py-0.5 font-medium text-foreground hover:bg-accent">{t(info.label)}</DropdownMenu.Trigger>
					<DropdownMenu.Content align="end" class="max-h-72 overflow-y-auto">
						<DropdownMenu.RadioGroup value={lang} onValueChange={(v) => (picked = v)}>
							{#each LANGUAGES as l (l.id)}<DropdownMenu.RadioItem value={l.id}>{t(l.label)}</DropdownMenu.RadioItem>{/each}
						</DropdownMenu.RadioGroup>
					</DropdownMenu.Content>
				</DropdownMenu.Root>
			{:else}
				<span class="px-1.5 font-medium text-foreground">{info.label}</span>
			{/if}
		</div>
	</Dialog.Content>
</Dialog.Root>

<!-- Every command by name, as F1 gives it. -->
<Command.Dialog bind:open={palette} title={t('Command palette…')} description={t('code.palette.help')}>
	<Command.Input placeholder={t('code.palette.placeholder')} />
	<Command.List>
		<Command.Empty>{t('No command found')}</Command.Empty>
		{#each MENUS as m (m.id)}
			<Command.Group heading={t(m.label)}>
				{#each COMMANDS.filter((c) => c.menu === m.id && c.id !== 'palette' && usable(c)) as c (c.id)}
					<Command.Item value={t(m.label) + ' ' + t(c.label)} onSelect={() => ((palette = false), later(c.id))}>
						{#if c.toggle}<Check class={cn(!toggles[c.id] && 'opacity-0')} />{/if}
						{t(c.label)}
						{#if c.keys}<Command.Shortcut>{c.keys}</Command.Shortcut>{/if}
					</Command.Item>
				{/each}
			</Command.Group>
		{/each}
	</Command.List>
</Command.Dialog>

<Dialog.Root bind:open={shortcuts}>
	<Dialog.Content class="sm:max-w-md">
		<Dialog.Header><Dialog.Title>{t('Keyboard shortcuts')}</Dialog.Title></Dialog.Header>
		<ul class="flex max-h-[60dvh] flex-col gap-1.5 overflow-y-auto text-sm">
			{#each COMMANDS.filter((c) => c.keys && usable(c)) as c (c.id)}
				<li class="flex items-center justify-between gap-3"><span>{t(c.label)}</span><Kbd>{c.keys}</Kbd></li>
			{/each}
			<li class="flex items-center justify-between gap-3"><span>{t('Add a cursor')}</span><Kbd>Ctrl+Click</Kbd></li>
			<li class="flex items-center justify-between gap-3"><span>{t('Suggestions')}</span><Kbd>Ctrl+Space</Kbd></li>
		</ul>
	</Dialog.Content>
</Dialog.Root>
