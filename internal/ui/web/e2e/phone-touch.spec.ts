import type { Locator } from '@playwright/test';
import { test, expect, type Page } from './fixtures';

// Touch gestures on a phone: a finger dragged over a window scrolls what is in
// it, not the page behind it.

test.skip(({ isMobile }) => !isMobile, 'phone only');

/** Drags a finger over the element (raw touch events: the browser turns them
 * into a scroll, or not): up (-1), as a person going on to read does, or down
 * (1), to see what is above. */
async function swipe(page: Page, over: Locator, dir: 1 | -1) {
	const box = await over.boundingBox();
	expect(box, 'it is on screen').toBeTruthy();
	const cdp = await page.context().newCDPSession(page);
	const x = Math.round(box!.x + box!.width / 2);
	let y = Math.round(box!.y + box!.height * (dir < 0 ? 0.8 : 0.2));
	await cdp.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [{ x, y }] });
	for (let i = 0; i < 12; i++) {
		y += dir * Math.max(2, Math.round((box!.height * 0.5) / 12));
		await cdp.send('Input.dispatchTouchEvent', { type: 'touchMove', touchPoints: [{ x, y }] });
		await page.waitForTimeout(16);
	}
	await cdp.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
}

/** Opens the window of a new container; answers it and the part that scrolls. */
async function newContainer(page: Page) {
	await page.goto('/container');
	await page.getByRole('button', { name: 'New container' }).click();
	const dialog = page.getByRole('dialog');
	await expect(dialog.getByLabel('Name', { exact: true })).toBeVisible();
	// (The window grows into place as it opens.)
	await page.waitForTimeout(400);
	const form = dialog.locator('[data-slot=tabs] > .overflow-y-auto');
	return { dialog, form };
}
const top = (l: Locator) => l.evaluate((el) => el.scrollTop);

test('the form of a new container scrolls under a finger, the page behind stays still', async ({ page }) => {
	const { form } = await newContainer(page);
	const behind = page.locator('main .overflow-y-auto').first();
	const before = await top(behind);
	await swipe(page, form, -1);
	await expect.poll(() => top(form)).toBeGreaterThan(50);
	expect(await top(behind)).toBe(before);
});

// Safari on an iPhone gives a drag that the window does not use to the page
// behind it. The page's guard cancels those drags (Chrome then sees them as
// cancelled too, which is what this checks) and leaves the form's own scroll.
test('drags the window cannot use are cancelled, the form still scrolls', async ({ page }) => {
	const { dialog, form } = await newContainer(page);
	await page.evaluate(() => {
		const w = window as unknown as { cancelled: string[] };
		w.cancelled = [];
		window.addEventListener('touchmove', (e) => {
			const where = (e.target as HTMLElement).closest('[data-slot=tabs] > .overflow-y-auto') ? 'form' : 'title';
			w.cancelled.push(`${where}:${e.defaultPrevented}`);
		});
	});
	const cancelled = () => page.evaluate(() => (window as unknown as { cancelled: string[] }).cancelled.splice(0));

	// The title does not scroll: the drag is cancelled.
	await swipe(page, dialog.locator('[data-slot=dialog-header]'), -1);
	expect(new Set(await cancelled())).toEqual(new Set(['title:true']));
	// The form at its top, finger going down: nothing to show, cancelled.
	await swipe(page, form, 1);
	expect(new Set(await cancelled())).toEqual(new Set(['form:true']));
	// Finger going up: the form scrolls.
	await swipe(page, form, -1);
	expect(await cancelled()).toContain('form:false');
	await expect.poll(() => top(form)).toBeGreaterThan(50);
});
