import { test, expect, member, make, noSidewaysScroll, theme, shot, H } from './fixtures';

// What the server allows each role is what the screen offers it: who only
// looks sees no way to change, and passwords are for an admin.

for (const mode of ['light', 'dark'] as const) {
	test(`each role is offered what it may do (${mode})`, async ({ page, isMobile }) => {
		const tag = `${mode}-${Date.now() % 100000}`;
		const made = [
			await make(page, 'config', `cfg-${tag}`, { data: { GREETING: 'hello' } }),
			await make(page, 'secret', `key-${tag}`, { data: { TOKEN: 'made-up' } }),
			await make(page, 'registry', `hub-${tag}`, { server: 'registry.example.com', username: 'deploy', password: 'made-up' }),
			// A database turned off: nothing is downloaded, and it still says how it is opened.
			await make(page, 'container', `db-${tag}`, { image: 'postgres:17', port: 5432, stopped: true, login: { type: 'postgres', user: 'postgres', database: 'shop', secret: `key-${tag}`, key: 'TOKEN' } })
		];
		try {
			// A viewer: everything to see, nothing to change.
			const vera = await member(page, 'Vera Reis', 'viewer');
			await theme(vera, mode);
			for (const [path, button] of [['/config', 'New config'], ['/secret', 'New secret'], ['/registry', 'New registry login']]) {
				await vera.goto(path);
				await expect(vera.getByRole('link', { name: new RegExp(`-${tag}$`) }).filter({ visible: true })).toBeVisible();
				await expect(vera.getByRole('button', { name: button })).toHaveCount(0);
			}
			await vera.goto(`/config/cfg-${tag}`);
			await expect(vera.getByRole('tabpanel', { name: 'Details' }).getByText('GREETING: hello')).toBeVisible();
			await expect(vera.getByRole('button', { name: 'Edit', exact: true })).toHaveCount(0);
			await vera.getByRole('button', { name: `Actions for cfg-${tag}` }).click();
			await expect(vera.getByRole('menuitem', { name: 'Copy name' })).toBeVisible();
			await expect(vera.getByRole('menuitem', { name: 'Delete' })).toHaveCount(0);
			await shot(vera, 'roles-viewer');
			await vera.context().close();

			// An editor changes what runs, and not what holds passwords.
			const bruno = await member(page, 'Bruno Reis', 'editor');
			await theme(bruno, mode);
			await bruno.goto('/config');
			await expect(bruno.getByRole('button', { name: 'New config' })).toBeVisible();
			for (const [path, button] of [[`/secret`, 'New secret'], ['/registry', 'New registry login']]) {
				await bruno.goto(path);
				await expect(bruno.getByRole('link', { name: new RegExp(`-${tag}$`) }).filter({ visible: true })).toBeVisible();
				await expect(bruno.getByRole('button', { name: button })).toHaveCount(0);
			}
			await bruno.goto(`/registry/hub-${tag}`);
			await expect(bruno.getByText('registry.example.com').first()).toBeVisible();
			await expect(bruno.getByRole('button', { name: 'Edit', exact: true })).toHaveCount(0);
			await expect(bruno.getByText('made-up')).toHaveCount(0);
			await bruno.goto(`/container/db-${tag}`);
			await bruno.getByRole('button', { name: `Actions for db-${tag}` }).click();
			await expect(bruno.getByRole('menuitem', { name: 'Turn on' })).toBeVisible();
			await expect(bruno.getByRole('menuitem', { name: 'How to open it' })).toHaveCount(0);
			await bruno.context().close();

			// An admin does both, and looks after the members.
			const ana = await member(page, 'Ana Lima', 'admin');
			await theme(ana, mode);
			await ana.goto('/registry');
			await expect(ana.getByRole('button', { name: 'New registry login' })).toBeVisible();
			await ana.goto(`/container/db-${tag}`);
			await ana.getByRole('button', { name: `Actions for db-${tag}` }).click();
			await ana.getByRole('menuitem', { name: 'How to open it' }).click();
			const login = ana.getByRole('dialog');
			await expect(login.getByText(`db-${tag}:5432`)).toBeVisible();
			await expect(login.getByText('made-up')).toHaveCount(0);
			await shot(ana, 'roles-login');
			await login.getByRole('button', { name: 'Show the password' }).click();
			await expect(login.getByText('made-up')).toBeVisible();
			await login.getByRole('button', { name: 'Close' }).first().click();
			await ana.goto('/settings/workspace');
			const members = ana.locator('#members');
			await expect(members.getByRole('button', { name: 'Add member' })).toBeVisible();
			await expect(ana.locator('#delete')).toHaveCount(0);
			if (isMobile)
				for (const target of [members.getByLabel('Role').first(), members.getByRole('button', { name: /^Remove / }).first()])
					expect((await target.boundingBox())!.height).toBeGreaterThanOrEqual(40);
			await noSidewaysScroll(ana);
			await shot(ana, 'roles-admin');
			await ana.context().close();
		} finally {
			for (const path of made.reverse()) await page.request.delete(path, { headers: H });
		}
	});
}
