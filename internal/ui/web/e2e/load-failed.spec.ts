import { test, expect, theme, make, noSidewaysScroll, H } from './fixtures';

// A page that could not load its data says so and tries again when asked;
// a delete the server refuses says why. The refusals are played here.
for (const mode of ['light', 'dark'] as const) {
	test(`a list that fails to load can be asked for again (${mode})`, async ({ page }) => {
		await theme(page, mode);
		let down = true;
		await page.route('**/api/v1/workspaces/*/infra/volume*', (r) =>
			down ? r.fulfill({ status: 500, json: { error: { code: 'internal', message: 'made-up failure' } } }) : r.fallback()
		);
		await page.goto('/volume');
		const alert = page.getByRole('alert').filter({ hasText: 'Part of this page could not be loaded' });
		await expect(alert).toContainText('made-up failure');
		await noSidewaysScroll(page);
		await page.screenshot({ path: `test-results/load-failed-${mode}-${test.info().project.name}.png` });
		down = false;
		await alert.getByRole('button', { name: 'Try again' }).click();
		await expect(alert).toHaveCount(0);
		await expect(page.getByRole('button', { name: 'New volume' })).toBeVisible();
	});
}

// Lists ask again by themselves: the first answer that comes takes the
// notice away, without anybody asking.
test('a server that does not answer is said until it does', async ({ page }) => {
	let down = true;
	await page.route('**/api/v1/workspaces/*/infra/volume*', (r) => (down ? r.abort() : r.fallback()));
	await page.goto('/volume');
	const alert = page.getByRole('alert').filter({ hasText: 'The server did not answer' });
	await expect(alert).toBeVisible();
	down = false;
	await expect(alert).toHaveCount(0, { timeout: 15_000 });

	down = true;
	await expect(alert).toBeVisible({ timeout: 15_000 });
	await page.goto('/config');
	await expect(page.getByRole('heading', { level: 1, name: 'Configs' })).toBeVisible();
	await expect(alert).toHaveCount(0);
});

test('a refused delete says why', async ({ page }) => {
	const name = `refused-${test.info().project.name}-${Date.now() % 100000}`;
	const config = await make(page, 'config', name, { data: { A: '1' } });
	await page.route(`**/api/v1/workspaces/*/infra/config/${name}*`, (r) =>
		r.request().method() === 'DELETE' && !r.request().url().includes('dryRun')
			? r.fulfill({ status: 409, json: { error: { code: 'conflict', message: 'made-up refusal' } } })
			: r.fallback()
	);
	await page.goto(`/config/${name}`);
	await page.getByRole('button', { name: `Actions for ${name}` }).click();
	await page.getByRole('menuitem', { name: 'Delete' }).click();
	await page.getByRole('alertdialog').getByRole('button', { name: 'Delete' }).click();
	await expect(page.getByText('made-up refusal')).toBeVisible();
	await expect(page).toHaveURL(new RegExp(`/config/${name}$`));
	await page.request.delete(config, { headers: H });
});
