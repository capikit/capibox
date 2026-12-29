// The throwaway server of the pictures (guide.mjs): starts it and fills a
// workspace with a made-up shop.
import { Database } from 'bun:sqlite';
import { spawn, spawnSync } from 'node:child_process';
import { cpSync, mkdirSync, mkdtempSync, openSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { get } from 'node:http';
import { tmpdir } from 'node:os';
import path from 'node:path';

const bin = path.resolve(process.env.CAPIBOX_BIN ?? '../../../dist/capibox');
const port = Number(process.env.SHOT_PORT ?? 7815);
export const base = `http://127.0.0.1:${port}`;
export const H = { 'X-Requested-With': 'capibox' };
export const email = 'ana@example.com';
export const password = `shots-${Math.random().toString(36).slice(2)}-${Date.now()}`;

// ---- the server -------------------------------------------------------------

const dir = mkdtempSync(path.join(tmpdir(), 'capibox-guide-'));
const env = {
	...process.env,
	CAPIBOX_DATA_DIR: path.join(dir, 'data'),
	CAPIBOX_PORT: String(port),
	// The visitors of the shop's address come from addresses of their own.
	CAPIBOX_TRUSTED_PROXIES: '127.0.0.1',
	CAPIBOX_MASTER_KEY_FILE: path.join(dir, 'master.key'),
	CAPIBOX_NEW_PASSWORD: password
};
writeFileSync(env.CAPIBOX_MASTER_KEY_FILE, spawnSync(bin, ['local', 'keygen']).stdout, { mode: 0o600 });
// The ready structures of this very source, as the server's own.
const templates = path.join(env.CAPIBOX_DATA_DIR, 'templates');
mkdirSync(templates, { recursive: true });
cpSync('../../../templates', templates, { recursive: true });
const made = spawnSync(bin, ['local', 'user', 'create', '--admin', '--email', email, '--name', 'Ana Lima'], { env, encoding: 'utf8' });
if (made.status !== 0) throw new Error(made.stderr);
const log = path.join(dir, 'server.log');
const server = spawn('sh', ['../../../scripts/with-cgroup.sh', bin, 'local', 'run'], { env, stdio: ['ignore', openSync(log, 'a'), openSync(log, 'a')] });

/** What the server wrote, for when something goes wrong. */
export const said = () => readFileSync(log, 'utf8');

/** Takes away what runs: containers go on without the server. */
let close = async () => {};

export async function stop() {
	await close().catch((e) => console.error(e));
	if (server.exitCode === null) {
		const gone = new Promise((ok) => server.once('exit', ok));
		server.kill('SIGTERM');
		await Promise.race([gone, wait(15_000)]);
	}
	spawnSync('chmod', ['-R', 'u+rwX', dir]); // folders of its containers that nobody may enter
	rmSync(dir, { recursive: true, force: true });
}
export const wait = (ms) => new Promise((ok) => setTimeout(ok, ms));

/** Asks until the answer is good, for a minute at most. */
export async function until(what, ask, ms = 60_000) {
	for (const end = Date.now() + ms; Date.now() < end; await wait(250)) {
		const got = await ask().catch(() => undefined);
		if (got) return got;
	}
	throw new Error(`${what}: not after ${ms / 1000} s`);
}

// ---- the shop ----------------------------------------------------------------

/** A moment as the server's database writes it. */
const stamp = (ms) => new Date(ms).toISOString().replace('T', ' ').replace('Z', '000+00:00');

/** Fills a workspace with the shop: two programs (small ones, under the names
 *  the pages give them) and all that goes with them, its address visited.
 *  Answers the workspace's id. */
export async function shop(api) {
	const call = async (method, url, data) => {
		const r = await api.fetch(`${base}/api/v1${url}`, { method, headers: H, data });
		if (!r.ok()) throw new Error(`${method} ${url}: ${r.status()} ${await r.text()}`);
		return (await r.text()) ? r.json() : undefined;
	};
	const { id: ws } = await call('POST', '/workspaces', { name: 'Harbor Coffee' });
	const project = 'Online shop';
	await call('POST', `/workspaces/${ws}/projects`, { name: project, description: 'The site, its stock and the report of each night' });
	const infra = `/workspaces/${ws}/infra`;
	const make = (kind, name, fields) => call('POST', `${infra}/${kind}`, { name, project, ...fields });
	const act = (kind, name, action, args = {}) => call('POST', `${infra}/${kind}/${encodeURIComponent(name)}/actions/${action}`, { args });

	// A pulled image is the whole server's; a name given to it, the workspace's.
	const small = 'traefik/whoami:latest';
	const image = { shop: 'ghcr.io/harbor-coffee/shop:1.4', stock: 'ghcr.io/harbor-coffee/stock:2.1' };
	if (!(await call('GET', `${infra}/image`)).some((i) => i.name === small)) await call('POST', `${infra}/image`, { name: small });
	for (const as of Object.values(image)) await act('image', small, 'tag', { as });
	close = async () => {
		close = async () => {};
		for (const of of ['shop', 'stock']) {
			await call('DELETE', `${infra}/domain/${of}.localhost`);
			await call('DELETE', `${infra}/container/${of}`);
		}
		await until('the copies to end', async () => !(await call('GET', `/workspaces/${ws}/containers`)).some((c) => c.state === 'running'));
		for (const as of Object.values(image)) await call('DELETE', `${infra}/image/${encodeURIComponent(as)}`);
	};

	await make('volume', 'uploads', {});
	await make('secret', 'shop', { data: { DB_PASSWORD: 'made-up' } });
	await make('config', 'shop', { data: { CURRENCY: 'USD' } });
	const listens = { WHOAMI_PORT_NUMBER: '8080' };
	await make('container', 'stock', { image: image.stock, port: 8080, health: '/health', memoryMb: 128, env: listens });
	await make('container', 'shop', { image: image.shop, port: 8080, copies: 2, health: '/health', memoryMb: 256, env: { ...listens, DB_PASSWORD: { secret: 'shop', key: 'DB_PASSWORD' } }, volumes: ['uploads:/uploads'] });
	await make('domain', 'shop.localhost', { to: 'shop' });
	await make('domain', 'stock.localhost', { to: 'stock' });
	await make('addresses', 'office', { cidrs: ['203.0.113.0/24', '198.51.100.17'] });
	await make('firewall', 'office-only', { domains: ['stock.localhost'], allow: ['office'] });
	await make('job', 'nightly-report', { image: 'alpine:3', command: ['sh', '-c', 'echo report written'], schedule: '0 3 * * *' });
	await act('job', 'nightly-report', 'run');
	for (const [name, mail, role] of [['Bruno Reis', 'bruno@example.com', 'editor'], ['Carla Souza', 'carla@example.com', 'viewer']]) {
		await call('POST', '/users', { name, email: mail, password: `${password}-${name}` });
		await call('POST', `/workspaces/${ws}/members`, { email: mail, role });
	}

	const visit = (at, from) =>
		new Promise((ok, no) => {
			const headers = { Host: `shop.localhost:${port}`, 'X-Forwarded-For': `203.0.113.${from}` };
			get({ host: '127.0.0.1', port, path: at, headers }, (r) => r.resume().on('end', () => ok(r.statusCode))).on('error', no);
		});
	const well = async () => {
		const { kinds } = await call('GET', `${infra}/summary`);
		return kinds.container.ok === 2 && kinds.domain.ok === 2 && (await call('GET', `${infra}/job/nightly-report`)).status?.summary === 'last run: success';
	};
	await until('the shop', async () => (await visit('/health', 7)) === 200 && (await well()));
	const visits = [['/', 24], ['/menu', 24], ['/about', 61], ['/', 61], ['/menu', 61], ['/menu/coffee', 118], ['/', 118], ['/contact', 24], ['/menu', 140], ['/', 140]];
	for (const [at, from] of visits) await visit(at, from);
	await until('the visits', async () => (await act('domain', 'shop.localhost', 'logs')).filter((v) => v.path !== '/health').length >= visits.length);
	// Made in a second; in the picture they came over the last hours.
	const db = new Database(path.join(env.CAPIBOX_DATA_DIR, 'capibox.db'));
	db.run('PRAGMA busy_timeout = 5000');
	db.run("DELETE FROM route_access WHERE path = '/health'");
	db.query('SELECT id FROM route_access WHERE workspace_id = ? ORDER BY at DESC').all(ws).forEach(({ id }, i) => {
		db.run('UPDATE route_access SET at = ?, duration_ms = ?, bytes = ? WHERE id = ?', [stamp(Date.now() - (2 + i * i * 3) * 60_000), 6 + ((i * 17) % 40), 2100 + ((i * 7919) % 30_000), id]);
	});
	db.close();
	return ws;
}
