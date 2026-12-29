import { test, expect, workspace, make, H, type Page } from './fixtures';

// A finger needs 40 px: every control of the main screens has that much to
// touch on a phone, its own size or the space around it (touch-area). Left out
// is a link in the middle of a sentence, which would cover the lines beside
// it.

test.skip(({ isMobile }) => !isMobile, 'phone only');

/** The controls on the screen with less than 40 px to touch. */
const small = (page: Page) =>
	page.evaluate(() => {
		const least = 39.5;
		const out: string[] = [];
		const controls = 'a[href], button, input:not([type=hidden]), select, textarea, [role=button], [role=tab], [role=switch], [role=checkbox], [role=radio], [role=combobox], [role=menuitem], [role=option]';
		for (const el of document.querySelectorAll<HTMLElement>(controls)) {
			const box = el.getBoundingClientRect();
			const look = getComputedStyle(el);
			if (!box.width || !box.height || box.right <= 0 || box.left >= innerWidth) continue;
			if (look.visibility === 'hidden' || look.opacity === '0' || look.pointerEvents === 'none') continue;
			if (el.closest('.sr-only, [aria-hidden=true]')) continue;
			const around = el.parentElement!;
			if (el.matches('a') && look.display === 'inline' && around.textContent!.trim().length > el.textContent!.trim().length) continue;
			let { width, height } = box;
			for (const part of ['::before', '::after']) {
				const p = getComputedStyle(el, part);
				if (p.content === 'none' || p.position !== 'absolute' || p.pointerEvents === 'none') continue;
				width = Math.max(width, parseFloat(p.width) || 0);
				height = Math.max(height, parseFloat(p.height) || 0);
			}
			const label = el.closest('label') ?? (el.id ? document.querySelector(`label[for="${CSS.escape(el.id)}"]`) : null);
			if (label) {
				const l = label.getBoundingClientRect();
				width = Math.max(width, l.width);
				height = Math.max(height, l.height);
			}
			if (width < least || height < least)
				out.push(`${Math.round(width)}x${Math.round(height)} ${el.tagName.toLowerCase()} "${(el.getAttribute('aria-label') || el.textContent || el.getAttribute('placeholder') || '').trim().replace(/\s+/g, ' ').slice(0, 40)}" ${el.dataset.slot ?? ''}`);
		}
		return [...new Set(out)];
	});

/** Looks at a screen once what it loads is there. */
async function look(page: Page, name: string, found: string[]) {
	await expect(page.locator('main')).toBeVisible();
	await page.waitForTimeout(700);
	found.push(...(await small(page)).map((s) => `${name}: ${s}`));
}

test('the main screens', async ({ page }) => {
	const tag = Date.now() % 100000;
	const made = [
		await make(page, 'config', `touch-${tag}`, { data: { A: '1' } }),
		await make(page, 'registry', `touch-${tag}`, { server: 'registry.example.com', username: 'deploy', password: 'made-up' })
	];
	const found: string[] = [];
	for (const path of ['/', '/container', '/domain', '/config', '/registry', '/running', `/config/touch-${tag}`, `/registry/touch-${tag}`, '/settings', '/settings/workspace', '/settings/server', '/nothing']) {
		await page.goto(path);
		await look(page, path, found);
	}
	for (const path of made) await page.request.delete(path, { headers: H });
	expect(found).toEqual([]);
});

test('the menus and the windows', async ({ page }) => {
	const found: string[] = [];
	await page.goto('/');
	for (const name of [/^Project: /, /^Workspace: /, 'More'] as const) {
		await page.getByRole('button', { name }).filter({ visible: true }).click();
		await expect(page.getByRole('menu')).toBeVisible();
		await look(page, String(name), found);
		await page.keyboard.press('Escape');
		await expect(page.getByRole('menu')).toHaveCount(0);
	}
	const dialog = page.getByRole('dialog');
	for (const [path, button] of [['/container', 'New container'], ['/domain', 'New domain'], ['/registry', 'New registry login']]) {
		await page.goto(path);
		await page.getByRole('button', { name: button }).click();
		await expect(dialog).toBeVisible();
		await look(page, button, found);
		await dialog.getByRole('tab', { name: 'YAML' }).click();
		await look(page, `${button} as YAML`, found);
	}
	expect(found).toEqual([]);
});

// The container is made up: this server runs none.
test('a project and the page of a container', async ({ page }) => {
	const found: string[] = [];
	const list = await (await page.request.get(`/api/v1/workspaces/${await workspace(page)}/projects`, { headers: H })).json();
	await page.goto(`/project/${list[0].id}`);
	await expect(page.getByRole('tab', { name: 'Activity' })).toBeVisible();
	await look(page, 'project', found);
	await page.getByRole('tab', { name: 'Activity' }).click();
	await look(page, 'activity of a project', found);

	const shop = {
		kind: 'container', name: 'shop', image: 'site:1', copies: 1, port: 8080,
		status: { state: 'ready', summary: '1/1 ready', details: { ready: 1, desired: 1, replicas: [{ id: 'a', name: 'shop-a1b2c', state: 'running', ready: true, exitCode: 0 }] } }
	};
	await page.route('**/api/**/infra/container/shop', (r) => r.fulfill({ json: shop }));
	await page.route('**/api/**/infra/container/shop/actions/why', (r) =>
		r.fulfill({ json: { kind: 'container', name: 'shop', works: true, path: [{ what: 'copies', state: 'ok', code: 'copies', args: { name: 'shop', ready: '1', desired: '1' }, text: 'shop: 1 of 1' }] } })
	);
	await page.route('**/api/**/infra/container/shop/actions/events', (r) =>
		r.fulfill({ json: [{ id: 'e', type: 'normal', reason: 'Started', message: 'copy shop-a1b2c started', count: 2, lastSeen: new Date().toISOString() }] })
	);
	await page.route('**/api/**/infra/container/shop/actions/revisions', (r) =>
		r.fulfill({ json: [2, 1].map((number) => ({ number, current: number === 2, createdAt: new Date().toISOString(), source: 'form', changes: ['image'], state: number === 2 ? 'complete' : 'replaced', spec: { image: `site:${number}` } })) })
	);
	await page.goto('/container/shop');
	await expect(page.getByText('shop-a1b2c')).toBeVisible();
	await look(page, 'container', found);
	for (const tab of ['Events', 'Versions', 'YAML']) {
		await page.getByRole('tab', { name: tab, exact: true }).click();
		await look(page, `container, ${tab}`, found);
	}
	expect(found).toEqual([]);
});
