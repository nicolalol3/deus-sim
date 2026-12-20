// Runs the simulator on every core, in the browser and in Node.
//
//   const engine = new Engine();
//   const report = await engine.run({ build: 'https://deuswow.com/builds?b=...' }, (message, done) => {});
//   engine.close();

const node = typeof process !== 'undefined' && process.versions?.node;

async function compile() {
	const url = new URL('./deussim.wasm.gz', import.meta.url);
	let packed;
	if (node) packed = await (await import('node:fs/promises')).readFile(url);
	else {
		const response = await fetch(url);
		if (!response.ok) throw new Error(`the simulator could not be downloaded (${response.status})`);
		packed = await response.arrayBuffer();
	}
	if (new Uint8Array(packed)[0] === 0) return WebAssembly.compile(packed); // Some servers send it already unpacked.
	const unpacked = new Blob([packed]).stream().pipeThrough(new DecompressionStream('gzip'));
	return WebAssembly.compile(await new Response(unpacked).arrayBuffer());
}

async function spawn() {
	const url = new URL('./worker.js', import.meta.url);
	if (!node) return new Worker(url, { type: 'module' });
	const { Worker: Thread } = await import('node:worker_threads');
	return new Thread(url);
}

class Simulator {
	#worker; #calls = new Map(); #next = 0; onJobs = () => {}; onProgress = () => {};

	async start(module) {
		this.#worker = await spawn();
		const receive = message => {
			if (message.progress) return this.onProgress(message.progress);
			if (message.batch) return this.onJobs(message);
			const call = this.#calls.get(message.id);
			this.#calls.delete(message.id);
			if ('error' in message) call.reject(new Error(message.error)); else call.resolve(message.value);
		};
		const fail = error => {
			for (const call of this.#calls.values()) call.reject(error instanceof Error ? error : new Error(error?.message || 'a worker stopped'));
			this.#calls.clear();
		};
		if (node) {
			this.#worker.on('message', receive);
			this.#worker.on('error', fail);
		} else {
			this.#worker.onmessage = event => receive(event.data);
			this.#worker.onerror = fail;
		}
		await this.call('start', { module });
		return this;
	}
	call(type, args = {}) {
		const id = ++this.#next;
		return new Promise((resolve, reject) => {
			this.#calls.set(id, { resolve, reject });
			this.#worker.postMessage({ id, type, ...args });
		});
	}
	answer(message) { this.#worker.postMessage(message); }
	stop() {
		for (const call of this.#calls.values()) call.reject(new Error('stopped'));
		this.#calls.clear();
		this.#worker?.terminate();
	}
}

export class Engine {
	#module; #main; #helpers; #count;

	constructor({ workers } = {}) {
		const cores = globalThis.navigator?.hardwareConcurrency || 4;
		this.#count = workers ?? Math.max(1, Math.min(10, cores - 1));
	}

	#compiled() { return this.#module ??= compile(); }
	#first() { return this.#main ??= this.#compiled().then(module => new Simulator().start(module)); }
	#others() {
		return this.#helpers ??= this.#compiled().then(module => Promise.all(Array.from({ length: this.#count }, () => new Simulator().start(module))));
	}

	/** Every value that a request can use. */
	async options() { return (await this.#first()).call('options'); }

	/** Reads the build of a request without simulating it. */
	async build(request) { return (await this.#first()).call('build', { request: JSON.stringify(request) }); }

	/** Simulates a request. `onProgress(message, done)` gets a number from 0 to 1. */
	async run(request, onProgress = () => {}) {
		const text = JSON.stringify(request);
		const main = await this.#first();
		main.onProgress = ({ message, done }) => onProgress(message, done);
		if (this.#count <= 1) return main.call('run', { request: text, alone: true });
		const helpers = this.#others();
		main.onJobs = async ({ batch, jobs }) => {
			try {
				main.answer({ batch, scores: await share(await helpers, text, JSON.parse(jobs)) });
			} catch (error) {
				main.answer({ batch, error: error.message });
			}
		};
		return main.call('run', { request: text });
	}

	/** Stops everything; the engine starts again by itself when used. */
	close() {
		const all = [this.#main?.then(main => [main]), this.#helpers];
		this.#main = this.#helpers = undefined;
		for (const group of all) group?.then(list => list.forEach(simulator => simulator.stop()), () => {});
	}
}

// Small groups of jobs, taken by the workers as they get free.
async function share(helpers, request, jobs) {
	const size = Math.max(1, Math.min(8, Math.ceil(jobs.length / helpers.length / 3)));
	const scores = new Array(jobs.length);
	let next = 0;
	await Promise.all(helpers.map(async helper => {
		while (next < jobs.length) {
			const start = next;
			next += size;
			const part = await helper.call('score', { request, jobs: JSON.stringify(jobs.slice(start, start + size)) });
			part.forEach((score, i) => { scores[start + i] = score; });
		}
	}));
	return scores;
}
