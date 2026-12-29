import { test, expect, theme, noSidewaysScroll, shot, make, H, type Page } from './fixtures';

// The first page: the place to begin while there is nothing, then what needs
// attention and how many of each kind there are.

/** Opens the panel in a workspace of its own, with nothing in it. */
async function empty(page: Page): Promise<string> {
	const r = await page.request.post('/api/v1/workspaces', { headers: H, data: { name: `Empty ${Date.now()}` } });
	expect(r.ok(), await r.text()).toBeTruthy();
	const { id } = await r.json();
	await page.addInitScript((ws) => localStorage.setItem('capibox.ws', ws), id);
	return id;
}

for (const mode of ['light', 'dark'] as const) {
	test(`with nothing made yet the overview is the place to begin (${mode})`, async ({ page, isMobile }) => {
		await theme(page, mode);
		await empty(page);
		await page.goto('/');
		const begin = page.getByRole('region', { name: 'Nothing runs here yet' });
		await expect(begin).toBeVisible();
		await expect(begin).toContainText('capibox container create site --image nginx:1.27-alpine --port 80');
		await expect(page.locator('a[data-kind]')).toHaveCount(0);
		const first = begin.getByRole('button', { name: 'New container' });
		if (isMobile) expect((await first.boundingBox())!.height).toBeGreaterThanOrEqual(40);
		await noSidewaysScroll(page);
		await shot(page, 'overview-empty');

		// Both buttons open the same window; one starts from an image of
		// one's own, the other from the first template.
		const dialog = page.getByRole('dialog', { name: 'New container' });
		await first.click();
		await expect(dialog.getByRole('radio').first()).toBeChecked();
		await dialog.getByRole('button', { name: 'Cancel' }).click();
		await expect(dialog).toBeHidden();
		await begin.getByRole('button', { name: 'From a template' }).click();
		await expect(dialog.getByRole('radio').nth(1)).toBeChecked();
		await dialog.getByLabel('Name', { exact: true }).fill('shop-db');
		await noSidewaysScroll(page);
	});

	// The counts are made up: this server runs no containers.
	test(`what is wrong comes first, then every kind (${mode})`, async ({ page }) => {
		await theme(page, mode);
		const tally = (total: number, bad = 0) => ({ total, ok: total - bad, busy: 0, bad, off: 0 });
		await page.route('**/api/v1/workspaces/*/infra/summary*', (r) =>
			r.fulfill({
				json: {
					kinds: { container: tally(3, 1), domain: tally(2), volume: tally(1), network: tally(1) },
					containers: tally(3, 1),
					failed: [{ kind: 'container', name: 'shop-db', reason: 'CrashLoop' }]
				}
			})
		);
		await page.goto('/');
		const wrong = page.getByRole('region', { name: '1 not working' });
		await expect(wrong.getByRole('link', { name: 'shop-db' })).toContainText('The program keeps ending');
		const card = (kind: string) => page.locator(`a[data-kind=${kind}]`);
		await expect(card('container').getByTestId('infra-count')).toHaveText('3');
		await expect(card('container')).toContainText('1 failed');
		await expect(card('job')).toContainText('None yet');
		expect((await wrong.boundingBox())!.y).toBeLessThan((await card('container').boundingBox())!.y);
		for (const group of ['Every day', 'Access', 'Images and settings'])
			await expect(page.getByRole('region', { name: group })).toBeVisible();
		await noSidewaysScroll(page);
		await shot(page, 'overview');
		await wrong.getByRole('link', { name: 'shop-db' }).click();
		await expect(page).toHaveURL(/\/container\/shop-db$/);
	});
}

// Each big card reads down one edge: the name, how many there are and what
// the kind is, beside the icon.
test('the cards line up', async ({ page }) => {
	await make(page, 'config', `cards-${Date.now()}-${test.info().project.name}`, { data: { A: '1' } });
	await page.goto('/');
	const cards = page.locator('a[data-kind]').filter({ has: page.locator('p') });
	await expect(cards.first()).toBeVisible();
	for (const card of await cards.all()) {
		const [icon, name, count, help] = await Promise.all(
			[card.locator('svg').first(), card.locator('.font-medium').first(), card.getByTestId('infra-count'), card.locator('p')].map(
				async (l) => (await l.boundingBox())!
			)
		);
		expect(Math.abs(count.x - name.x)).toBeLessThan(1);
		expect(Math.abs(help.x - name.x)).toBeLessThan(1);
		expect(icon.x + icon.width).toBeLessThan(name.x);
		expect(Math.abs(icon.y + icon.height / 2 - (name.y + name.height / 2)), 'the icon is level with the name').toBeLessThan(1.5);
	}
});

// Every kind has its own address: the rail leads to all of them, and the bar
// of a phone to the most used, with the others under "More".
test('the menu leads to every list, and an unknown address says so', async ({ page, isMobile }) => {
	await page.goto('/');
	const nav = page.getByRole('navigation', { name: 'Main sections' }).filter({ visible: true });
	const lists = [
		['Containers', 'container'], ['Domains', 'domain'], ['Jobs', 'job'], ['Volumes', 'volume'], ['Secrets', 'secret'],
		['Firewalls', 'firewall'], ['Addresses', 'addresses'], ['Networks', 'network'], ['Services', 'service'],
		['Images', 'image'], ['Builds', 'build'], ['Registry logins', 'registry'], ['Configs', 'config'], ['Running now', 'running']
	];
	for (const [name, path] of lists) {
		if (isMobile && !['container', 'domain', 'volume'].includes(path)) {
			await nav.getByRole('button', { name: 'More' }).click();
			await page.getByRole('menuitem', { name, exact: true }).click();
		} else await nav.getByRole('link', { name, exact: true }).click();
		await expect(page).toHaveURL(new RegExp(`/${path}$`));
		await expect(page.getByRole('heading', { level: 1, name })).toBeVisible();
	}
	await nav.getByRole('link', { name: 'Overview' }).click();
	await expect(page.getByRole('heading', { level: 1, name: 'Overview' })).toBeVisible();

	for (const path of ['/nothing', '/infra', '/infra/container']) {
		await page.goto(path);
		await expect(page.getByRole('heading', { name: 'Page not found' })).toBeVisible();
	}
	await page.getByRole('link', { name: 'Go to the overview' }).click();
	await expect(page.getByRole('heading', { level: 1, name: 'Overview' })).toBeVisible();
});

// A server that does not enforce limits says so where things run, not in a
// list of addresses.
test('limits that are not enforced are told where things run', async ({ page }) => {
	await page.route(/\/api\/v1\/workspaces\/[^/]+\/infra$/, (r) => r.fulfill({ json: { engine: 'native', limitsNote: 'cgroups unavailable' } }));
	for (const [path, told] of [['/', 1], ['/container', 1], ['/job', 1], ['/running', 1], ['/firewall', 0], ['/secret', 0]] as const) {
		const answered = page.waitForResponse(/\/infra$/);
		await page.goto(path);
		await answered;
		await page.waitForLoadState('networkidle');
		await expect(page.getByText('Memory and CPU limits are not enforced')).toHaveCount(told);
	}
});

// In a short window the list of the rail scrolls; "Collapse" stays in sight.
test('the rail fits a short window, and collapses to its icons', async ({ page, isMobile }) => {
	test.skip(!!isMobile, 'a phone has the bar at the bottom');
	await page.setViewportSize({ width: 1280, height: 420 });
	await page.goto('/');
	const rail = page.getByRole('complementary');
	const last = rail.getByRole('link', { name: 'Running now' });
	const collapse = rail.getByRole('button', { name: 'Collapse sidebar' });
	await expect(collapse).toBeInViewport({ ratio: 1 });
	await expect(last).not.toBeInViewport();
	await last.scrollIntoViewIfNeeded();
	await expect(last).toBeInViewport({ ratio: 1 });
	await expect(collapse).toBeInViewport({ ratio: 1 });
	await shot(page, 'rail-short');
	await collapse.click();
	const expand = rail.getByRole('button', { name: 'Expand sidebar' });
	await expect(expand).toBeVisible();
	await expect.poll(async () => (await rail.boundingBox())!.width).toBeLessThan(80);
	await page.reload(); // the choice stays
	await expect(expand).toBeVisible();
	await rail.getByRole('link', { name: 'Domains' }).hover();
	await expect(page.locator('[data-slot=tooltip-content]')).toContainText('Domains');
	await shot(page, 'rail-narrow');
});
