// Takes the pictures of the README and of the pages of docs/ (docs/images), from
// a throwaway server with a made-up shop (guide-shop.mjs). From internal/ui/web:
//
//   CAPIBOX_BIN=../../../dist/capibox bun screenshots/guide.mjs [picture…]
//
//   CAPIBOX_BIN  the program to photograph
//   SHOT_OUT     where the pictures go (docs/images)
//
// The shop runs two small images, traefik/whoami and alpine:3, which are
// downloaded. Look at each picture before it goes in (docs/development.md,
// "Check a picture").
import { chromium } from '@playwright/test';
import { mkdirSync, writeFileSync } from 'node:fs';
import path from 'node:path';
import { dict } from '../src/lib/i18n/dict.ts';
import { H, base, email, password, said, shop, stop, until, wait } from './guide-shop.mjs';

const only = process.argv.slice(2);
const out = path.resolve(process.env.SHOT_OUT ?? '../../../docs/images');

/** The words of the interface, in English. */
const t = (key) => (dict[key] ?? [key])[0];

/** The size of a picture; a longer screen asks for more. */
const size = { width: 1280, height: 800 };
const tall = { width: size.width, height: 960 };

/** Each picture: the screen, and what to do there before it is taken. */
const pictures = {
	'new-container': async (page) => {
		await page.goto('/container');
		await page.getByRole('button', { name: t('kind.container.new') }).click();
		const form = page.getByRole('dialog');
		await form.getByRole('textbox').first().fill('shop-db');
		await form.getByText('PostgreSQL', { exact: true }).click();
		await form.getByRole('textbox').first().evaluate((e) => e.closest('[data-slot=field]').scrollIntoView());
	},
	container: async (page) => {
		await page.goto('/container/shop');
		await page.getByText('shop.localhost').first().waitFor();
	},
	domain: async (page) => {
		await page.setViewportSize(tall);
		await page.goto('/domain/shop.localhost');
		await page.getByRole('tab', { name: t('infra.access') }).click();
		await page.getByText('/menu/coffee').locator('visible=true').first().waitFor();
	}
};

const browser = await chromium.launch();
let failed = 0;
try {
	await until('the server', async () => (await fetch(`${base}/api/v1/health`)).ok);
	const door = await browser.newContext({ baseURL: base });
	const enter = await door.request.post('/api/v1/auth/login', { headers: H, data: { email, password } });
	if (!enter.ok()) throw new Error(`sign-in: ${enter.status()}`);
	const storageState = await door.storageState();
	const ws = await shop(door.request);
	const ctx = await browser.newContext({ baseURL: base, storageState, viewport: size, locale: 'en-US', timezoneId: 'America/Sao_Paulo', colorScheme: 'dark', deviceScaleFactor: 1 });
	await ctx.addInitScript((ws) => {
		localStorage.setItem('capibox.ws', ws);
		localStorage.setItem('capibox.locale', 'en');
		localStorage.setItem('mode-watcher-mode', 'dark');
	}, ws);
	const page = await ctx.newPage();
	page.setDefaultTimeout(8000);
	// The tour and the cookie notice, once.
	await page.goto('/');
	for (const name of [t('Skip the tour'), t('cookies.ok')]) await page.getByRole('button', { name }).click({ timeout: 2500 }).catch(() => {});
	mkdirSync(out, { recursive: true });
	for (const [name, open] of Object.entries(pictures)) {
		if (only.length && !only.includes(name)) continue;
		try {
			await page.setViewportSize(size);
			await open(page);
			await wait(900);
			await page.mouse.move(size.width / 2, 3);
			await wait(300);
			const file = await page.screenshot({ animations: 'disabled' });
			writeFileSync(path.join(out, `${name}.png`), file);
			console.log(name, `${Math.round(file.length / 1024)} KB`);
		} catch (e) {
			failed++;
			console.log(name, 'FAILED', String(e.message).slice(0, 900));
			await page.screenshot({ path: path.join(out, `${name}-failed.png`) }).catch(() => {});
		}
	}
	await ctx.close();
} catch (e) {
	console.error(e, said().split('\n').slice(-15).join('\n'));
	failed++;
} finally {
	await stop();
	await browser.close();
}
process.exit(failed ? 1 : 0);
