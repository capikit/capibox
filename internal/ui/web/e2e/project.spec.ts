import { test, expect, theme, noSidewaysScroll, shot, workspace, make, H } from './fixtures';

// A project keeps names together: chosen at the top it narrows the lists, and
// its own page says what is in it, by kind.

for (const mode of ['light', 'dark'] as const) {
	test(`a project is made, filled, renamed and deleted (${mode})`, async ({ page }) => {
		await theme(page, mode);
		const tag = `${test.info().project.name}-${mode}-${Date.now() % 100000}`;
		const name = `Shop ${tag}`;
		await page.goto('/');
		await page.getByRole('button', { name: /^Project: / }).click();
		await shot(page, 'project-menu');
		await page.getByRole('menuitem', { name: 'New project' }).click();
		const ask = page.getByRole('dialog');
		await ask.getByLabel('Name', { exact: true }).fill(name);
		await ask.getByRole('button', { name: 'Create' }).click();

		// Its page, empty, and chosen for the whole panel.
		await expect(page).toHaveURL(/\/project\/[\w-]+$/);
		const address = page.url();
		await expect(page.getByRole('heading', { level: 1, name })).toBeVisible();
		await expect(page.getByText(`Nothing in ${name} yet`)).toBeVisible();
		await expect(page.getByRole('button', { name: `Project: ${name}` })).toBeVisible();
		await noSidewaysScroll(page);

		const config = await make(page, 'config', `cfg-${tag}`, { project: name, data: { A: '1' } });
		const secret = await make(page, 'secret', `key-${tag}`, { project: name, data: { TOKEN: 'made-up' } });
		await page.reload();
		await expect(page.getByRole('region', { name: /^Secrets/ }).getByRole('link')).toHaveAttribute('href', `/secret/key-${tag}`);
		await expect(page.getByRole('region', { name: /^Configs/ }).getByRole('link')).toContainText('1 key');
		await noSidewaysScroll(page);
		await shot(page, 'project');

		await page.getByRole('button', { name: 'Edit' }).click();
		await ask.getByLabel('Description').fill('What the shop needs');
		await ask.getByRole('button', { name: 'Save' }).click();
		await expect(page.getByText('What the shop needs')).toBeVisible();
		await page.getByRole('tab', { name: 'Activity' }).click();
		await expect(page).toHaveURL(/tab=activity/);
		await expect(page.getByText('edited the project').first()).toBeVisible();
		await noSidewaysScroll(page);
		await shot(page, 'project-activity');

		// Not while something is in it.
		await page.getByRole('tab', { name: 'What is in it' }).click();
		await page.getByRole('button', { name: 'Delete project' }).click();
		await expect(page.getByText('A project with something in it is not deleted')).toBeVisible();
		await expect(page.getByRole('alertdialog')).toHaveCount(0);
		for (const path of [config, secret]) expect((await page.request.delete(path, { headers: H })).ok()).toBeTruthy();
		await page.reload();
		await expect(page.getByText(`Nothing in ${name} yet`)).toBeVisible();
		await page.getByRole('button', { name: 'Delete project' }).click();
		await page.getByRole('alertdialog').getByRole('button', { name: 'Delete' }).click();
		await expect(page).toHaveURL(/\/$/);
		await expect(page.getByRole('button', { name: 'Project: All projects' })).toBeVisible();
		await page.goto(address);
		await expect(page.getByRole('heading', { name: 'No such project' })).toBeVisible();
	});
}

// One project or all of them: the lists and the counts follow the choice at
// the top, and what is made goes into it.
test('the panel follows the chosen project', async ({ page }) => {
	const ws = await workspace(page);
	const tag = `${test.info().project.name}-${Date.now().toString(36)}`;
	const project = `Harbor ${tag}`;
	const projects = `/api/v1/workspaces/${ws}/projects`;
	const { id } = await (await page.request.post(projects, { headers: H, data: { name: project } })).json();
	const made = [await make(page, 'config', `menu-${tag}`, { project, data: { A: '1' } }), await make(page, 'config', `loose-${tag}`, { data: { A: '1' } })];
	const link = (name: string) => page.getByRole('link', { name, exact: true }).filter({ visible: true });
	try {
		await page.goto('/config');
		await expect(link(`loose-${tag}`)).toBeVisible();
		await page.goto(`/config?project=${id}`);
		await expect(link(`menu-${tag}`)).toBeVisible();
		await expect(link(`loose-${tag}`)).toHaveCount(0);
		// The choice stays from one list to the next.
		await page.goto('/volume');
		await expect(page.getByText(`Nothing in ${project} yet`)).toBeVisible();
		await expect(page).toHaveURL(new RegExp(`project=${id}`));
		await page.goto('/');
		await expect(page.locator('a[data-kind=config]').getByTestId('infra-count')).toHaveText('1');
		await page.goto('/config');
		await page.getByRole('button', { name: 'New config' }).click();
		await expect(page.getByRole('dialog').getByRole('combobox', { name: 'Project' })).toContainText(project);
	} finally {
		await page.evaluate((k) => localStorage.removeItem(k), `capibox.project.${ws}`);
		for (const path of made) await page.request.delete(path, { headers: H });
		await page.request.delete(`${projects}/${id}`, { headers: H });
	}
});

// An AI agent works with the key of a person: what it did is told apart, and
// can be seen alone.
test("a project's activity can show only what AI agents did", async ({ page, isMobile }) => {
	const ws = await workspace(page);
	const tag = `${test.info().project.name}-${Date.now().toString(36)}`;
	const project = `Harbor agents ${tag}`;
	const projects = `/api/v1/workspaces/${ws}/projects`;
	const { id } = await (await page.request.post(projects, { headers: H, data: { name: project } })).json();
	const { key, token } = await (await page.request.post('/api/v1/api-keys', { headers: H, data: { name: tag, scopes: ['mcp'] } })).json();
	const made = [await make(page, 'config', `person-${tag}`, { project, data: { A: '1' } })];
	try {
		const answer = await page.request.post('/api/v1/mcp', {
			headers: { Authorization: `Bearer ${token}`, Accept: 'application/json, text/event-stream' },
			data: {
				jsonrpc: '2.0',
				id: 1,
				method: 'tools/call',
				params: { name: 'create_resource', arguments: { workspace: ws, yaml: `kind: config\nname: agent-${tag}\nproject: ${project}\ndata: {A: "1"}\n` } }
			}
		});
		expect(await answer.text()).toContain('created');
		made.push(made[0].replace('person-', 'agent-'));

		await page.goto(`/project/${id}?tab=activity`);
		const done = page.getByRole('tabpanel', { name: 'Activity' });
		const person = done.getByRole('link', { name: `person-${tag}` });
		const agent = done.getByRole('link', { name: `agent-${tag}` });
		await expect(person).toBeVisible();
		await expect(agent).toBeVisible();
		if (isMobile) {
			await page.getByRole('combobox', { name: 'Filter activity' }).click();
			await page.getByRole('option', { name: 'AI agents' }).click();
		} else await page.getByRole('group', { name: 'Filter activity' }).getByText('AI agents').click();
		await expect(person).toHaveCount(0);
		await expect(agent).toBeVisible();
		await noSidewaysScroll(page);
		await shot(page, 'project-activity-agents');
	} finally {
		for (const path of made) await page.request.delete(path, { headers: H });
		await page.request.delete(`${projects}/${id}`, { headers: H });
		await page.request.delete(`/api/v1/api-keys/${key.id}`, { headers: H });
	}
});
