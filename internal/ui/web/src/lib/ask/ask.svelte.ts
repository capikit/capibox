// Confirmations and short text questions, asked with the panel's own dialogs
// (AskDialogs.svelte, mounted once in the layout) instead of the browser's
// confirm() and prompt().

type Confirm = { kind: 'confirm'; title: string; body?: string; action: string; destructive: boolean; resolve: (ok: boolean) => void };
type Prompt = { kind: 'prompt'; title: string; body?: string; label: string; action: string; max?: number; resolve: (v: string | null) => void };

export const asking = $state<{ current: Confirm | Prompt | null }>({ current: null });

/** Takes what is being asked off the screen, answered with no. */
function dismiss() {
	const cur = asking.current;
	asking.current = null;
	if (cur?.kind === 'confirm') cur.resolve(false);
	else cur?.resolve(null);
}

export function confirmAction(opts: { title: string; body?: string; action: string; destructive?: boolean }): Promise<boolean> {
	dismiss();
	return new Promise((resolve) => {
		asking.current = { kind: 'confirm', destructive: false, ...opts, resolve };
	});
}

/** Asks for a short text (max: its longest); null when the person gives up. */
export function askText(opts: { title: string; body?: string; label: string; action: string; max?: number }): Promise<string | null> {
	dismiss();
	return new Promise((resolve) => {
		asking.current = { kind: 'prompt', ...opts, resolve };
	});
}
