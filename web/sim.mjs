#!/usr/bin/env node
// Command line of the simulator, for people and for AI assistants. Needs only Node 18 or later.
//
//   node sim.mjs request.json          simulate the request in a file
//   node sim.mjs '{"build":"..."}'     simulate the request given here
//   node sim.mjs - < request.json      read the request from the standard input
//   node sim.mjs --options             every ability, talent, glyph, buff and setting which a request can use
//   node sim.mjs --build '{...}'       read a build without simulating it
//   --text                             a short readable summary instead of JSON
import { readFileSync } from 'node:fs';
import { availableParallelism, cpus } from 'node:os';
import { Engine } from './engine.js';

const flags = new Set(process.argv.slice(2).filter(argument => argument.startsWith('--')));
const [source] = process.argv.slice(2).filter(argument => !argument.startsWith('--'));
const engine = new Engine({ workers: Math.max(1, Math.min(12, (availableParallelism?.() ?? cpus().length) - 1)) });

function read() {
	if (source === undefined && process.stdin.isTTY) {
		console.error(readFileSync(new URL(import.meta.url), 'utf8').split('\n').slice(1, 10).map(line => line.slice(3)).join('\n'));
		process.exit(2);
	}
	const text = source === undefined || source === '-' ? readFileSync(0, 'utf8') : source.trim().startsWith('{') ? source : readFileSync(source, 'utf8');
	return JSON.parse(text.replace(/^\uFEFF/, ''));
}

function summary(report) {
	if (report.error) return `Error: ${report.error}`;
	const main = report.goal === 'hps' ? report.hps : report.goal === 'tps' ? report.threat : report.dps;
	const rows = (report.goal === 'hps' ? report.healing : report.damage) ?? [];
	return [
		`${report.goal.toUpperCase()} ${main.average} (+/- ${main.error})${report.goal === 'tps' ? `, DPS ${report.dps.average}` : ''}${report.outOfManaSeconds > 1 ? `, out of mana for ${report.outOfManaSeconds} s` : ''}`,
		'', 'Rotation:', ...report.rotation.map((line, i) => `  ${i + 1}. ${line}`),
		'', 'Sources:', ...rows.slice(0, 15).map(row => `  ${String(row.share).padStart(5)}%  ${String(row.perSecond).padStart(7)}/s  ${row.source === 'Player' ? '' : row.source + ': '}${row.name}`),
		'', `Setup: ${Object.entries(report.setup).filter(([, value]) => value && value !== 'none').map(([name, value]) => `${name}=${value}`).join(', ')}`,
		...(report.statWeights ? ['', 'Value of one point:', ...report.statWeights.filter(weight => weight.value).map(weight => `  ${weight.stat} ${weight.value} (+/- ${weight.error})`)] : []),
		...report.warnings.map(warning => `\nWarning: ${warning}`),
	].join('\n');
}

let failed = false;
try {
	let result;
	if (flags.has('--options')) result = await engine.options();
	else if (flags.has('--build')) result = await engine.build(read());
	else result = await engine.run(read(), (message, done) => process.stderr.isTTY && process.stderr.write(`\r${Math.round(done * 100)}% ${message}`.padEnd(70)));
	if (process.stderr.isTTY) process.stderr.write('\r'.padEnd(70) + '\r');
	failed = Boolean(result.error);
	console.log(flags.has('--text') && result.goal !== undefined || result.error && flags.has('--text') ? summary(result) : JSON.stringify(result, null, 1));
} catch (error) {
	failed = true;
	console.log(JSON.stringify({ error: error.message }));
}
engine.close();
process.exitCode = failed ? 1 : 0;
