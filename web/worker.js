// One copy of the simulator. Works as a web worker and as a Node worker thread.
import './wasm_exec.js';

const node = typeof process !== 'undefined' && process.versions?.node;
const port = node ? (await import('node:worker_threads')).parentPort : self;
const send = message => port.postMessage(message);
const waiting = new Map();
let nextBatch = 0;

async function handle({ id, type, ...args }) {
	const sim = globalThis.deusSim;
	switch (type) {
		case 'start': {
			const go = new globalThis.Go();
			const ready = new Promise(resolve => { globalThis.deusSimReady = resolve; });
			go.run(await WebAssembly.instantiate(args.module, go.importObject));
			await ready;
			return true;
		}
		case 'options': return JSON.parse(sim.options());
		case 'build': return JSON.parse(sim.build(args.request));
		case 'score': {
			const scores = sim.score(args.request, args.jobs);
			if (scores instanceof Error) throw scores;
			return scores;
		}
		case 'run':
			return JSON.parse(await sim.run(args.request,
				(message, done) => send({ run: id, progress: { message, done } }),
				args.alone ? undefined : (_, jobs) => new Promise((resolve, reject) => {
					const batch = ++nextBatch;
					waiting.set(batch, { resolve, reject });
					send({ run: id, batch, jobs });
				})));
	}
	throw new Error(`unknown message ${type}`);
}

async function receive(message) {
	if (message.batch) { // The scores asked by a running search.
		const { resolve, reject } = waiting.get(message.batch);
		waiting.delete(message.batch);
		if (message.error) reject(new Error(message.error)); else resolve(message.scores);
		return;
	}
	try {
		send({ id: message.id, value: await handle(message) });
	} catch (error) {
		send({ id: message.id, error: String(error?.message ?? error) });
	}
}

if (node) port.on('message', receive); else port.onmessage = event => receive(event.data);
