import { test, expect, make, H } from './fixtures';
import type { BrowserContext, Page } from '@playwright/test';

/** What was copied, read by a page that has the browser's clipboard. */
async function copied(context: BrowserContext, page: Page) {
	await context.grantPermissions(['clipboard-read']);
	const other = await context.newPage();
	await other.goto('/healthz');
	await other.bringToFront();
	const text = await other.evaluate(() => navigator.clipboard.readText());
	await other.close();
	await page.bringToFront();
	return text;
}

// A panel opened by its address on plain HTTP has no navigator.clipboard.
test('copying works on a panel without HTTPS', async ({ page, context }) => {
	await page.addInitScript(() => Object.defineProperty(Navigator.prototype, 'clipboard', { get: () => undefined }));

	// From a menu, which keeps the focus to itself.
	const name = `copy-${test.info().project.name}-${Date.now() % 100000}`;
	const config = await make(page, 'config', name, { data: { A: '1' } });
	await page.goto('/config');
	await page.getByRole('button', { name: `Actions for ${name}` }).filter({ visible: true }).click();
	await page.getByRole('menuitem', { name: 'Copy name' }).click();
	await expect(page.getByText('Copied')).toBeVisible();
	expect(await copied(context, page)).toBe(name);
	await page.request.delete(config, { headers: H });

	// A command, whose button itself says so.
	const r = await page.request.post('/api/v1/workspaces', { headers: H, data: { name: `Copy ${Date.now()}` } });
	expect(r.ok(), await r.text()).toBeTruthy();
	await page.addInitScript((ws) => localStorage.setItem('capibox.ws', ws), (await r.json()).id);
	await page.goto('/');
	const block = page.locator('[data-slot=code-block]');
	await block.getByRole('button', { name: 'Copy' }).click();
	await expect(block.getByRole('button', { name: 'Copied' })).toBeVisible();
	expect(await copied(context, page)).toBe('capibox container create site --image nginx:1.27-alpine --port 80');
});
