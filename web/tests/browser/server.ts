import { spawn, spawnSync, type ChildProcess } from 'node:child_process';
import { randomBytes } from 'node:crypto';
import { cpSync, existsSync, mkdirSync, mkdtempSync, renameSync, rmSync, writeFileSync } from 'node:fs';
import { createServer, type AddressInfo } from 'node:net';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

// Almagest refuses settings that it does not know, so these names do not begin with ALMAGEST.
// TEST_PROGRAM is the real program, and TEST_MADEUP the one that makes books: go build ./cmd/almagest and ./tests/madeup.
const program = need('TEST_PROGRAM');
const madeup = need('TEST_MADEUP');

function need(name: string): string {
	const path = process.env[name];

	if (!path || !existsSync(path)) {
		throw new Error(`${name} must be the path of a program that was built before`);
	}

	return path;
}

// A port that is free now. The system chooses it.
async function freePort(): Promise<number> {
	const probe = createServer();
	await new Promise<void>((resolve) => probe.listen(0, '127.0.0.1', resolve));
	const { port } = probe.address() as AddressInfo;
	await new Promise((resolve) => probe.close(resolve));

	return port;
}

// Almagest is one running server with its own empty data folder and its own books.
export class Almagest {
	readonly owner = { username: 'anna', password: 'test-' + randomBytes(12).toString('base64url') };
	readonly #dir = mkdtempSync(join(tmpdir(), 'almagest-browser-'));
	#process: ChildProcess | undefined;
	#log = '';

	private constructor(readonly url: string) {}

	// start runs the program. Without any call of books(), the folder for the books does not exist, as in a new container.
	static async start(): Promise<Almagest> {
		const server = new Almagest(`http://127.0.0.1:${await freePort()}`);
		mkdirSync(join(server.#dir, 'data'));
		writeFileSync(join(server.#dir, 'almagest.yml'), `data:\n  dir: ${JSON.stringify(join(server.#dir, 'data'))}\nlibrary_roots:\n  - ${JSON.stringify(server.library())}\n`);
		server.#process = spawn(program, ['serve'], { env: server.#environment(), stdio: ['ignore', 'pipe', 'pipe'] });
		server.#process.stdout?.on('data', (text) => (server.#log += text));
		server.#process.stderr?.on('data', (text) => (server.#log += text));

		for (let i = 0; i < 100; i++) {
			const ready = await fetch(server.url + '/readyz').then((answer) => answer.ok, () => false);

			if (ready) {
				return server;
			}

			await new Promise((resolve) => setTimeout(resolve, 100));
		}

		await server.stop();
		throw new Error('the program did not start:\n' + server.#log);
	}

	#environment() {
		return { ...process.env, ALMAGEST_CONFIG: join(this.#dir, 'almagest.yml'), ALMAGEST_SERVER_LISTEN: this.url.slice('http://'.length) };
	}

	// library('Novels') is the folder that the page shows as Novels.
	library(...parts: string[]): string {
		return join(this.#dir, 'library', ...parts);
	}

	// books makes the first count made-up books in a folder. Called again with a larger number, it adds the new ones only.
	books(folder: string, count: number): void {
		mkdirSync(this.library(folder), { recursive: true });
		this.#run(madeup, ['-dir', this.library(folder), '-books', String(count)]);
	}

	// unplug takes a folder away, like a disk that is not connected, and plug brings it back.
	unplug(folder: string): void {
		renameSync(this.library(folder), join(this.#dir, 'unplugged-' + folder));
	}

	plug(folder: string): void {
		renameSync(join(this.#dir, 'unplugged-' + folder), this.library(folder));
	}

	// lose deletes everything in a folder and makes the first count books again.
	lose(folder: string, count: number): void {
		rmSync(this.library(folder), { recursive: true });
		this.books(folder, count);
	}

	copy(from: string, to: string): void {
		cpSync(this.library(from), this.library(to), { recursive: true });
	}

	// setupCode runs the command that an owner runs, and gives for example "K7QMX-2RVTA-PLN4C-WZ3HD".
	setupCode(): string {
		const code = this.#run(program, ['setup']).match(/[A-Z2-7]{5}(-[A-Z2-7]{5}){3}/)?.[0];

		if (!code) {
			throw new Error('"almagest setup" printed no code');
		}

		return code;
	}

	#run(path: string, args: string[]): string {
		const { status, stdout, stderr } = spawnSync(path, args, { env: this.#environment(), encoding: 'utf8' });

		if (status !== 0) {
			throw new Error(`${args.join(' ')} ended with ${status}: ${stdout}${stderr}`);
		}

		return stdout;
	}

	// log is everything that the program has written. No password, no name and no search text may ever be in it.
	log(): string {
		return this.#log;
	}

	// ask sends a request to the API without a browser, to prepare a test quickly.
	async ask(method: string, path: string, body?: unknown, token?: string): Promise<{ status: number; data: any }> {
		const answer = await fetch(this.url + '/api/v1' + path, {
			method,
			headers: { ...(body === undefined ? {} : { 'Content-Type': 'application/json' }), ...(token ? { Authorization: 'Bearer ' + token } : {}) },
			body: body === undefined ? undefined : JSON.stringify(body)
		});
		const text = await answer.text();

		return { status: answer.status, data: text ? JSON.parse(text) : undefined };
	}

	// token signs in as an app and gives the token for ask.
	async token(user = this.owner): Promise<string> {
		return (await this.ask('POST', '/auth/token', { ...user, label: 'test' })).data.token;
	}

	// ready makes the owner account, a library for each folder, and scans them. It is what first-start.spec.ts does by hand.
	async ready(...folders: string[]): Promise<string> {
		await this.ask('POST', '/auth/setup', { code: this.setupCode(), ...this.owner });
		const token = await this.token();

		for (const name of folders) {
			await this.ask('POST', '/libraries', { name, kind: 'EBOOK', path: this.library(name) }, token);
		}

		await this.scan(token);

		return token;
	}

	// scan scans everything and waits for the end.
	async scan(token: string): Promise<void> {
		await this.ask('POST', '/scans', {}, token);

		for (let i = 0; i < 600; i++) {
			if ((await this.ask('GET', '/scans', undefined, token)).data.running === null) {
				return;
			}

			await new Promise((resolve) => setTimeout(resolve, 100));
		}

		throw new Error('the scan did not end within a minute');
	}

	async stop(): Promise<void> {
		const running = this.#process;

		if (running && running.exitCode === null) {
			const ended = new Promise((resolve) => running.once('exit', resolve));
			running.kill();
			await ended;
		}

		rmSync(this.#dir, { recursive: true, force: true, maxRetries: 20, retryDelay: 100 });
	}
}
