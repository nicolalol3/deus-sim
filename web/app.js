import { Engine } from './engine.js';

const $ = selector => document.querySelector(selector);
const STORE = 'deus-sim';

/** Creates an element: h('p.note', { title: 'x' }, 'text', child). */
function h(name, attributes, ...children) {
	const [tag, ...classes] = name.split('.');
	const element = document.createElement(tag);
	if (classes.length) element.className = classes.join(' ');
	element.append(...children.flat(3).filter(child => child !== null && child !== undefined && child !== false));
	for (const [key, value] of Object.entries(attributes ?? {})) {
		if (key.startsWith('on')) element.addEventListener(key.slice(2), value);
		else if (key in element) element[key] = value;
		else element.setAttribute(key, value);
	}
	return element;
}
const key = name => name.toLowerCase().replace(/[^a-z0-9]/g, '');
/** "critRating" to "Crit rating". */
const words = name => {
	if (name === 'mp5') return 'MP5';
	const text = name.replace(/([A-Z])/g, ' $1').toLowerCase().trim();
	return text.charAt(0).toUpperCase() + text.slice(1);
};
const number = (value, digits = 0) => value.toLocaleString('en', { maximumFractionDigits: digits, minimumFractionDigits: digits });

/** Adds the missing parts to a request. */
function complete(saved) {
	const base = { build: '', goal: '', setup: {}, fight: {}, consumables: [], rotation: [], ...saved };
	base.gear = { preset: 'auto', stats: {}, effects: [], ...saved?.gear };
	base.buffs = { preset: 'raid', set: {}, ...saved?.buffs };
	return structuredClone(base);
}
const lineText = line => typeof line === 'string' ? line : line.spell + (line.if ? ` if ${line.if}` : '');

let engine = new Engine();
let options;          // What a request can use.
let examples = {};
let everything;       // All that can be added to a build.
let request = load(); // What the form shows.
let info = null;      // The build as the simulator reads it.
let rotationText = request.rotation.map(lineText).join('\n');
let ownRotation = Boolean(rotationText);
let spellNames = [];  // What the rotation can use, known after a simulation.
let running = false;
const past = [];      // The simulations of this session.

function load() {
	try {
		const [, kind, text] = /^#(r|json)=(.*)$/s.exec(location.hash) ?? [];
		return complete(JSON.parse(kind === 'r' ? decode(text) : kind === 'json' ? decodeURIComponent(text) : localStorage.getItem(STORE) ?? '{}'));
	} catch {
		return complete();
	}
}
function encode(text) {
	return btoa(String.fromCharCode(...new TextEncoder().encode(text))).replaceAll('+', '-').replaceAll('/', '_').replaceAll('=', '');
}
function decode(text) {
	return new TextDecoder().decode(Uint8Array.from(atob(text.replaceAll('-', '+').replaceAll('_', '/')), letter => letter.charCodeAt(0)));
}

/** The request without the fields left empty. */
function clean() {
	const tidy = value => {
		if (Array.isArray(value)) return value.length ? value.map(tidy) : undefined;
		if (value && typeof value === 'object') {
			const entries = Object.entries(value).map(([name, part]) => [name, tidy(part)]).filter(([, part]) => part !== undefined);
			return entries.length ? Object.fromEntries(entries) : undefined;
		}
		return value === '' || value === null || value === false ? undefined : value;
	};
	const { buffs, rotation, ...rest } = request;
	if (ownRotation) rest.rotation = rotationText.split('\n').map(line => line.trim()).filter(Boolean);
	if (rest.gear.preset === 'auto') rest.gear = { ...rest.gear, preset: '' };
	const result = tidy(rest) ?? {};
	// A buff that is switched off has to stay in the list.
	result.buffs = { preset: buffs.preset, ...(Object.keys(buffs.set).length ? { set: { ...buffs.set } } : {}) };
	return result;
}

function save() {
	try { localStorage.setItem(STORE, JSON.stringify(clean())); } catch { /* Private window. */ }
}

// ---------------------------------------------------------------- Form parts

const field = (label, control) => h('label', null, label, control);

function input(object, name, { placeholder = '', type = 'number', onchange } = {}) {
	return h('input', { type, ...(type === 'number' ? { step: 'any' } : {}), placeholder: String(placeholder ?? ''), value: object[name] ?? '', oninput: event => {
		if (event.target.value === '') delete object[name];
		else object[name] = type === 'number' ? Number(event.target.value) : event.target.value;
		onchange?.();
		save();
	} });
}

function pick(choices, value, onchange, attributes) {
	const list = choices.map(choice => Array.isArray(choice) ? choice : [choice, words(choice)]);
	return h('select', { value, onchange: event => { onchange(event.target.value); save(); }, ...attributes }, list.map(([id, label]) => h('option', { value: id }, label)));
}

function select(object, name, choices, onchange) {
	return pick(choices, object[name] ?? '', value => {
		if (value === '') delete object[name]; else object[name] = value;
		onchange?.();
	});
}

function check(label, checked, onchange, title = '') {
	return h('label.check', { title }, h('input', { type: 'checkbox', checked, onchange: event => { onchange(event.target.checked); save(); } }), label);
}

/** A part which keeps its open or closed state when the card is drawn again. */
const opened = new Map();
function fold(title, open, ...children) {
	return h('details', { open: opened.get(title) ?? open, ontoggle: event => opened.set(title, event.target.open) }, h('summary', null, title), children);
}

// ---------------------------------------------------------------- Build

function listEverything() {
	const { trees, racials, glyphs } = options.catalogue;
	const list = new Map();
	const add = entry => {
		const id = entry.kind + entry.name;
		if (!list.has(id)) list.set(id, { ...entry, search: `${entry.name} ${entry.group ?? ''} ${entry.kind}`.toLowerCase() });
	};
	for (const tree of trees) {
		for (const spell of tree.spells) add({ kind: 'Ability', name: spell.name, group: tree.class, cost: `${spell.ae / 2} AE` });
		for (const talent of tree.talents) add({ kind: 'Talent', name: `${tree.class}: ${talent.name}`, group: tree.name, max: talent.ranks.length, cost: talent.te ? `${talent.te} TE a point` : `${talent.ae / 2} AE` });
	}
	for (const racial of racials) add({ kind: 'Racial', name: racial.name, cost: '' });
	for (const glyph of glyphs) add({ kind: 'Glyph', name: glyph.name, cost: glyph.kind, title: glyph.desc });
	return [...list.values()];
}

let readNumber = 0;
/** Reads a build (a link, or lists of names) and shows it. */
async function readBuild(source) {
	const turn = ++readNumber;
	const result = await engine.build(source).catch(error => ({ error: error.message }));
	if (turn !== readNumber) return;
	info = result;
	if (!result.error) {
		request.build = result.link;
		for (const part of ['abilities', 'talents', 'racials', 'glyphs']) delete request[part]; // They are in the link.
		for (const [name, value] of Object.entries(request.setup)) {
			if (name in SETUP && !result.choices[name]?.includes(value) && !(name === 'pet' && result.choices.pet)) delete request.setup[name];
		}
	}
	save();
	drawBuild();
	drawSetup();
}

function forget() {
	readNumber++;
	info = null;
	request.build = '';
	save();
	drawBuild();
	drawSetup();
}

function edit(change) {
	const { abilities = [], talents = {}, racials = [], glyphs = [] } = info?.error ? {} : info ?? {};
	const lists = structuredClone({ abilities, talents, racials, glyphs });
	change(lists);
	info = { ae: 0, te: 0, warnings: [], choices: {}, link: '', ...(info?.error ? {} : info), ...lists }; // The next click may come before the answer.
	return lists.abilities.length + Object.keys(lists.talents).length ? readBuild(lists) : forget();
}

const buildCard = h('section.card');
const search = { text: '', kind: '' };

function drawBuild() {
	const ready = info && !info.error;
	const link = h('input', { type: 'text', placeholder: 'https://deuswow.com/builds?b=60~…', value: request.build, 'aria-label': 'Build link', onkeydown: event => event.key === 'Enter' && read(), onpaste: () => setTimeout(read) });
	const read = () => link.value.trim().startsWith('{') ? paste(link.value) : link.value.trim() ? readBuild({ build: link.value.trim() }) : forget();
	const find = (kind, name) => everything.find(entry => entry.kind === kind && entry.name === name);
	const button = (sign, label, change) => h('button', { 'aria-label': label, title: label, onclick: () => edit(change) }, sign);
	const group = (title, chips) => chips.length ? [h('h3', null, `${title} (${chips.length})`), h('div.chips', null, chips)] : [];
	const names = (list, kind, short = name => name) => info[list].map(name => h('span.chip', { title: find(kind, name)?.title ?? '' }, short(name), button('×', `Remove ${name}`, lists => { lists[list] = lists[list].filter(other => other !== name); })));
	const talents = () => Object.entries(info.talents).sort(([a], [b]) => a.localeCompare(b)).map(([name, points]) => {
		const max = find('Talent', name)?.max ?? points;
		return h('span.chip', null, max > 1 ? `${name} ${points}/${max}` : name,
			points < max ? button('+', `Add a point to ${name}`, lists => { lists.talents[name]++; }) : null,
			button(points > 1 ? '−' : '×', `Remove a point from ${name}`, lists => { if (--lists.talents[name] <= 0) delete lists.talents[name]; }));
	});
	buildCard.replaceChildren(h('h2', null, 'Build'), h('div.row', null, link, h('button', { onclick: read }, 'Load')),
		...(ready ? [
			h('p.note', null, `${info.ae} of 60 AE, ${info.te} of 51 TE · `, h('a', { href: info.link, target: '_blank', rel: 'noreferrer' }, 'open in the build maker')),
			...info.warnings.map(text => h('p.warning', null, text)),
			...group('Abilities', names('abilities', 'Ability')), ...group('Talents', talents()),
			...group('Racials', names('racials', 'Racial')), ...group('Glyphs', names('glyphs', 'Glyph', name => name.replace('Glyph of ', ''))),
		] : [info?.error ? h('p.error', null, info.error) : h('p.note', null, 'Paste a link of the Deus build maker or a request in JSON, search abilities and talents below, or open an example: ',
			pick([['', 'choose…'], ...Object.keys(examples).map(name => [name, name])], '', name => use({ ...examples[name], buffs: { preset: request.buffs.preset } }), { 'aria-label': 'Example builds', style: 'width: auto' }))]),
		finder(ready));
}

/** A whole request, as an AI writes it. */
function paste(text) {
	try {
		return use(JSON.parse(text));
	} catch (error) {
		drawResults({ error: `This is not a valid request: ${error.message}` });
	}
}

function finder(ready) {
	const lists = { Ability: 'abilities', Racial: 'racials', Glyph: 'glyphs' };
	const owned = entry => Boolean(ready) && (entry.kind === 'Talent' ? entry.name in info.talents : info[lists[entry.kind]].includes(entry.name));
	const found = h('div.found', { hidden: true });
	const draw = () => {
		const parts = search.text.toLowerCase().split(/\s+/).filter(Boolean);
		found.hidden = !parts.length;
		if (found.hidden) return;
		const matches = everything.filter(entry => (!search.kind || entry.kind === search.kind) && parts.every(part => entry.search.includes(part)));
		found.replaceChildren(...matches.slice(0, 80).map(entry => h('button', { disabled: owned(entry), title: entry.title ?? '', onclick: () => edit(build => {
			if (entry.kind === 'Talent') build.talents[entry.name] = entry.max;
			else build[lists[entry.kind]].push(entry.name);
		}) }, h('span', null, entry.name), h('span', null, owned(entry) ? 'in the build' : [entry.kind === 'Glyph' ? '' : entry.kind === 'Ability' ? entry.group : entry.kind.toLowerCase(), entry.cost].filter(Boolean).join(' · ')))));
		if (!matches.length) found.append(h('p.note', { style: 'padding: 0 10px 8px' }, 'Nothing found.'));
	};
	const box = h('input', { type: 'search', placeholder: 'Add: fireball, warlock talent, glyph of imp…', 'aria-label': 'Search abilities, talents, racials and glyphs', value: search.text, oninput: event => { search.text = event.target.value; draw(); } });
	const kind = pick([['', 'Everything'], ['Ability', 'Abilities'], ['Talent', 'Talents'], ['Racial', 'Racials'], ['Glyph', 'Glyphs']], search.kind, value => { search.kind = value; draw(); }, { 'aria-label': 'Kind', style: 'width: auto' });
	draw();
	return h('div', { style: 'margin-top: 12px' }, h('div.row', null, box, kind), found);
}

// ---------------------------------------------------------------- Gear

const SHEET = ['strength', 'agility', 'stamina', 'intellect', 'spirit', 'attackPower', 'rangedAttackPower', 'spellPower', 'meleeHit', 'spellHit', 'meleeCrit', 'spellCrit', 'hasteRating', 'expertiseRating', 'armorPenetrationRating', 'mp5', 'armor', 'mana', 'health'];
const PERCENT = { meleeHit: 'Melee hit %', spellHit: 'Spell hit %', meleeCrit: 'Melee crit %', spellCrit: 'Spell crit %' };
const PRESETS = [['auto', 'Typical, automatic'], ['caster', 'Typical caster'], ['healer', 'Typical healer'], ['melee', 'Typical dual wield'], ['melee2h', 'Typical two-hand'], ['ranged', 'Typical ranged'], ['tank', 'Typical tank'], ['sheet', 'My character sheet']];
const TWO_HANDS = ['axe', 'mace', 'sword'];
const gearCard = h('section.card');

function drawGear() {
	const { gear } = request;
	const sheet = gear.mode === 'sheet';
	const automatic = gear.preset === 'auto';
	const base = sheet ? {} : options.gearPresets[gear.preset] ?? {};
	const usual = Object.fromEntries(Object.entries(base.stats ?? {}).map(([name, value]) => [key(name), value]));
	gearCard.replaceChildren(h('h2', null, 'Gear'),
		h('div.row', null, pick(PRESETS, sheet ? 'sheet' : gear.preset || 'auto', value => {
			if (sheet || value === 'sheet') gear.stats = {};
			if (value === 'sheet') gear.mode = 'sheet'; else delete gear.mode;
			gear.preset = value === 'sheet' ? '' : value;
			if (value === 'sheet') opened.set('Stats and weapons', true);
			drawGear();
		}, { 'aria-label': 'Gear', style: 'flex: 1' })),
		h('p.note', null, sheet ? 'Copy the numbers of your character sheet, with this build and without buffs. What you leave empty is taken as if you had no items. Fill in your weapons too.'
			: 'Average raid gear of level 60. To use yours, write the totals from items and enchants over the numbers below.'),
		fold('Stats and weapons', Object.keys(gear.stats).length > 0,
			h('div.grid', { style: 'margin-top: 8px' }, (sheet ? SHEET : options.stats).map(name => field(PERCENT[name] ?? words(name), input(gear.stats, name, { placeholder: sheet ? '' : automatic ? 'auto' : usual[key(name)] ?? 0 })))),
			h('div.weapon.head', null, h('span'), h('span', null, 'Type'), h('span', null, 'Min'), h('span', null, 'Max'), h('span', null, 'Speed')),
			weapon('Main hand', 'mainHand', base, options.weapons.filter(type => !['shield', 'offhand'].includes(type))),
			weapon('Off hand', 'offHand', base, options.weapons.filter(type => !['staff', 'polearm'].includes(type))),
			weapon('Ranged', 'ranged', base, options.rangedWeapons),
			h('div.grid', { style: 'margin-top: 8px' }, field('Ammo DPS', input(gear, 'ammoDps', { placeholder: automatic ? 'auto' : base.ammoDps ?? 0 })))),
		fold('Trinkets and item effects', gear.effects.length > 0,
			gear.effects.map((effect, i) => effectForm(effect, () => { gear.effects.splice(i, 1); save(); drawGear(); })),
			h('button', { style: 'margin-top: 8px', onclick: () => { gear.effects.push({ name: `Trinket ${gear.effects.length + 1}`, trigger: 'use', duration: 20, cooldown: 120, stats: { spellPower: 100 } }); save(); drawGear(); } }, 'Add an effect')),
		fold('Consumables', request.consumables.length > 0,
			h('div.grid', { style: 'margin-top: 8px' }, options.consumables.map(item => check(item.name, request.consumables.includes(item.name), on => {
				request.consumables = request.consumables.filter(name => name !== item.name);
				if (on) request.consumables.push(item.name);
			}, Object.entries(item.stats).map(([name, value]) => `+${value} ${words(name)}`).join(', '))))));
}

function weapon(title, slot, base, types) {
	const { gear } = request;
	const own = gear[slot] ?? {};
	const usual = base[slot] ?? {};
	const shown = own.type ? own.type + (own.twoHand && TWO_HANDS.includes(own.type) ? '2' : '') : '';
	const keep = () => { if (Object.keys(own).length) gear[slot] = own; else delete gear[slot]; };
	const choices = [['', usual.type ? `${words(usual.type)}${usual.twoHand ? ', two-hand' : ''}` : gear.preset === 'auto' ? 'Automatic' : 'None']];
	if (choices[0][1] !== 'None') choices.push(['none', 'None']);
	for (const type of types) {
		choices.push([type, words(type)]);
		if (slot === 'mainHand' && TWO_HANDS.includes(type)) choices.push([`${type}2`, `${words(type)}, two-hand`]);
	}
	return h('div.weapon', null, h('span', null, title), pick(choices, shown, value => {
		if (value === '') delete gear[slot];
		else {
			own.type = value.replace('2', '');
			if (value.endsWith('2')) own.twoHand = true; else delete own.twoHand;
			keep();
		}
		drawGear();
	}, { 'aria-label': `${title} type` }), ['min', 'max', 'speed'].map(name => {
		const box = input(own, name, { placeholder: own.type ? 0 : usual[name] ?? '', onchange: keep });
		box.setAttribute('aria-label', `${title} ${name}`);
		// The numbers count only together with the type.
		box.disabled = !own.type || own.type === 'none' || own.type === 'shield' || own.type === 'offhand';
		return box;
	}));
}

const TRIGGERS = { use: 'On use', hit: 'Weapon hit', weaponCrit: 'Weapon crit', spell: 'Harmful spell hit', spellCrit: 'Harmful spell crit', heal: 'Heal', cast: 'Any cast' };
function effectForm(effect, remove) {
	const [[name, value] = []] = Object.entries(effect.stats ?? {});
	const stat = { name, value };
	const statChanged = () => { if (stat.name) effect.stats = { [stat.name]: stat.value ?? 0 }; else delete effect.stats; };
	const damage = { min: effect.damage?.[0], max: effect.damage?.[1] };
	const damageChanged = () => { if (damage.min || damage.max) effect.damage = [damage.min ?? damage.max, damage.max ?? damage.min]; else delete effect.damage; };
	return h('div.effect', null, h('div.grid', null,
		field('Name', input(effect, 'name', { type: 'text' })), field('Happens on', select(effect, 'trigger', options.effectTriggers.map(id => [id, TRIGGERS[id] ?? words(id)]))),
		field('Stat', select(stat, 'name', [['', 'None'], ...options.stats], statChanged)), field('Amount', input(stat, 'value', { onchange: statChanged })),
		field('Lasts (seconds)', input(effect, 'duration')), field('Cooldown (seconds)', input(effect, 'cooldown')),
		field('Chance %', input(effect, 'chance')), field('Or procs a minute', input(effect, 'ppm')), field('Stacks', input(effect, 'maxStacks')),
		field('Damage, min', input(damage, 'min', { onchange: damageChanged })), field('Damage, max', input(damage, 'max', { onchange: damageChanged })),
		field('School', select(effect, 'school', [['', 'Physical'], 'arcane', 'fire', 'frost', 'holy', 'nature', 'shadow'])),
		field('Mana back', input(effect, 'mana')), field('Extra attacks', input(effect, 'extraAttacks'))),
	h('button', { style: 'margin-top: 8px', onclick: remove }, 'Remove'));
}

// ---------------------------------------------------------------- Fight and buffs

const fightCard = h('section.card');

function drawFight() {
	const { fight, buffs, setup } = request;
	const tank = request.goal === 'tps' || setup.tank;
	fightCard.replaceChildren(h('h2', null, 'Fight'),
		h('div.grid', null,
			field('Measure', select(request, 'goal', [['', 'Damage (DPS)'], ['hps', 'Healing (HPS)'], ['tps', 'Threat of a tank (TPS)']], drawFight)),
			field('Buffs from others', pick([['raid', 'Full raid'], ['solo', 'None']], buffs.preset, value => { buffs.preset = value; buffs.set = {}; drawFight(); })),
			field('Duration (seconds)', input(fight, 'duration', { placeholder: 300 })), field('Enemies', input(fight, 'targets', { placeholder: 1 }))),
		fold('Enemy details', false, h('div.grid', { style: 'margin-top: 8px' },
			field('Level', input(fight, 'level', { placeholder: 63 })), field('Armor', input(fight, 'armor', { placeholder: 3731 })),
			field('Type', select(fight, 'type', [['', 'Any'], ...options.bossTypes])), field('Resistances', input(fight, 'resistance', { placeholder: 0 })),
			field('Duration varies by ± seconds', input(fight, 'variation', { placeholder: 0 })), field('% of time below 20% health', input(fight, 'execute20', { placeholder: 20 })),
			field('% of time below 25% health', input(fight, 'execute25', { placeholder: 25 })), field('% of time below 35% health', input(fight, 'execute35', { placeholder: 35 })),
			tank ? [field('Boss hit, before armor', input(fight, 'bossDamage', { placeholder: 1800 })), field('Boss swing (seconds)', input(fight, 'bossSpeed', { placeholder: 2 })), field('Healing you get a second', input(fight, 'healingHps', { placeholder: 0 }))] : null)),
		fold('Choose each buff', Object.keys(buffs.set).length > 0, Object.entries({ raid: 'From the raid', party: 'From the party', player: 'Only on you', debuff: 'On the enemy' }).map(([kind, title]) =>
			[h('h3', null, title), h('div.grid', null, options.buffs.filter(item => item.kind === kind).map(buffField))])));
}

function buffField(item) {
	const { buffs } = request;
	const standard = buffs.preset === 'raid' ? Number(item.inRaid ?? 0) : 0;
	const value = item.name in buffs.set ? Number(buffs.set[item.name]) : standard;
	const set = level => { if (level === standard) delete buffs.set[item.name]; else buffs.set[item.name] = level; };
	const label = words(item.name);
	if (item.max === 1) return check(label, value > 0, on => set(on ? 1 : 0));
	if (item.max === 2) return field(label, pick([['0', 'No'], ['1', 'Yes'], ['2', 'Improved']], String(value), level => set(Number(level))));
	return field(label, h('input', { type: 'number', min: 0, value, oninput: event => { set(Number(event.target.value) || 0); save(); } }));
}

// ---------------------------------------------------------------- Setup and rotation

const SETUP = { form: 'Form', stance: 'Stance', pet: 'Pet', seal: 'Seal', aura: 'Aura', blessing: 'Your blessing', shield: 'Elemental shield', warlockArmor: 'Warlock armor', mageArmor: 'Mage armor', imbueMH: 'Main hand imbue', imbueOH: 'Off hand imbue', earthTotem: 'Earth totem', airTotem: 'Air totem', fireTotem: 'Fire totem', waterTotem: 'Water totem' };
const CONDITIONS = [
	['missing', 'its own effect is not active; missing<3 also when it ends within 3 seconds'], ['stacks<5', 'how many times its effect is stacked'],
	['buff:Clearcasting', 'you have another effect; debuff: is for the enemy, nobuff: and nodebuff: are the opposite'], ['ready:Bestial Wrath', 'another ability can be used; cooldown:Bestial Wrath>20 looks at the time left'],
	['instant', 'it has no cast time now'], ['cp>=4', 'combo points; also rage>50, energy<40, mana<30 (mana in percent)'],
	['execute20', 'the enemy is below 20% health; also execute25 and execute35'], ['targets>2', 'the number of enemies; also time<10 and timeleft>15, in seconds'], ['missing and spread=3', 'keeps its effect on 3 enemies'],
];
const setupCard = h('section.card');

function drawSetup() {
	const { setup } = request;
	const choices = info?.choices ?? {};
	const mode = (own, label) => h('label.check', null, h('input', { type: 'radio', name: 'rotation', checked: ownRotation === own, onchange: () => { ownRotation = own; save(); drawSetup(); } }), label);
	const petChoices = () => choices.pet.length > 8 || choices.pet.some(pet => options.hunterPets.some(name => key(name) === key(pet))) ? [...new Set([...choices.pet, ...options.hunterPets.map(key)])] : choices.pet;
	setupCard.replaceChildren(h('h2', null, 'Setup and rotation'),
		h('div.row', null, mode(false, 'Find the best rotation'), mode(true, 'Use my priority list')),
		ownRotation ? priorityList() : h('p.note', null, 'Hundreds of priority lists and setups are tried, and the best one is kept.'),
		fold('Choices before the fight', Object.keys(setup).length > 0,
			h('p.note', null, 'What you leave on automatic is chosen by the simulator.'),
			h('div.grid', { style: 'margin-top: 8px' },
				field('Fights from', select(setup, 'style', [['', 'Automatic'], ['melee', 'Melee'], ['ranged', 'Range, with a weapon'], ['caster', 'Range, with spells']])),
				Object.entries(SETUP).filter(([name]) => choices[name]?.length).map(([name, label]) => field(label, select(setup, name, [['', 'Automatic'], ...(name === 'pet' ? petChoices() : choices[name])]))),
				field('Reaction (milliseconds)', input(setup, 'reaction', { placeholder: 100 })), field('Base mana', input(setup, 'baseMana', { placeholder: 1400 }))),
			h('div.row', { style: 'margin-top: 8px' }, check('The boss attacks me', Boolean(setup.tank), on => { if (on) setup.tank = true; else delete setup.tank; drawFight(); }),
				info?.abilities?.includes('Righteous Fury') ? check('Righteous Fury', Boolean(setup.righteousFury), on => { if (on) setup.righteousFury = true; else delete setup.righteousFury; }) : null)),
		fold('Precision', false, h('div.grid', { style: 'margin-top: 8px' },
			field('Fights simulated', input(request, 'iterations', { placeholder: 500 })), field('Rotation search', select(request, 'search', [['', 'Normal'], 'quick', 'thorough'])),
			field('Random seed', input(request, 'seed', { placeholder: 1 })), check('Combat log of one fight', Boolean(request.log), on => { request.log = on; }))));
}

function priorityList() {
	const area = h('textarea', { rows: Math.max(8, rotationText.split('\n').length + 1), spellcheck: false, value: rotationText, 'aria-label': 'Priority list', placeholder: 'Combustion if missing\nLiving Bomb if missing\nPyroblast if instant\nCooldowns\nFireball', oninput: event => { rotationText = event.target.value; save(); } });
	const add = name => {
		const lines = area.value ? area.value.replace(/\n*$/, '\n') : '';
		area.value = rotationText = lines + name;
		save();
		area.focus();
	};
	return h('div', { style: 'margin-top: 8px' }, area,
		spellNames.length ? h('div.chips', { style: 'margin-top: 6px' }, spellNames.map(name => h('button', { onclick: () => add(name) }, name))) : null,
		fold('How to write it', false, h('div.note', null,
			'One ability on each line, the most important first: the first one that can be used is cast. "Cooldowns" uses every cooldown without a line of its own. After "if" there can be conditions, joined by "and" or "or":',
			h('ul', null, CONDITIONS.map(([code, text]) => h('li', null, h('code', null, code), `: ${text}`))))));
}

// ---------------------------------------------------------------- Results

const UNITS = { dps: 'DPS', hps: 'HPS', tps: 'TPS' };
const scoreOf = report => report.goal === 'hps' ? report.hps : report.goal === 'tps' ? report.threat : report.dps;

/** A header starting with # is a column of numbers. */
function table(headers, rows) {
	return h('div.scroll', null, h('table', null, h('thead', null, h('tr', null, headers.map(text => h(text.startsWith('#') ? 'th.n' : 'th', null, text.replace('#', ''))))), h('tbody', null, rows)));
}
const cell = text => h('td.n', null, text);
const bar = share => h('td.bar', null, h('i', { style: `width: ${Math.max(0, share) * 100}%` }));

function sources(title, rows) {
	if (!rows.length) return null;
	const top = Math.max(...rows.map(row => row.share), 1);
	return h('section.card', null, h('h2', null, title), table(['Ability', '', '#a second', '#share', '#casts', '#average', '#crit'], rows.map(row => {
		const name = row.source === 'Player' ? row.name : `${row.source}: ${row.name}`;
		return h('tr', { 'data-tip': `${name}\n${number(row.perSecond, 1)} a second, ${number(row.share, 1)}% of the total\n${number(row.casts, 1)} casts in a fight\n${number(row.crit, 1)}% crit, ${number(row.miss, 1)}% missed or avoided` },
			h('td', null, name), bar(row.share / top), cell(number(row.perSecond, 1)), cell(`${number(row.share, 1)}%`), cell(number(row.casts, 1)), cell(number(row.averageHit)), cell(row.crit ? `${number(row.crit)}%` : ''));
	})));
}

function rotationCard(report) {
	if (!report.rotation.length) return null;
	const setup = Object.entries(report.setup).filter(([name, value]) => (name in SETUP || name === 'style') && value && value !== 'none');
	return h('section.card', null, h('h2', null, 'Rotation'),
		h('ol.rotation', null, report.rotation.map(line => {
			const at = line.indexOf(' if ');
			return h('li', null, at < 0 ? line : [line.slice(0, at), h('em', null, line.slice(at))]);
		})),
		h('p.note', null, setup.map(([name, value]) => `${name === 'style' ? 'Fights from' : SETUP[name]}: ${value}`).join(' · ')),
		h('button', { style: 'margin-top: 8px', onclick: () => {
			rotationText = report.rotation.join('\n');
			ownRotation = true;
			for (const [name, value] of setup) request.setup[name] = value;
			save();
			drawSetup();
			setupCard.scrollIntoView({ behavior: 'smooth' });
		} }, 'Edit this rotation'));
}

function weightsCard(report) {
	if (!report.statWeights) return null;
	const useful = report.statWeights.filter(weight => Math.abs(weight.value) > weight.error);
	const top = Math.max(...useful.map(weight => weight.value), .01);
	return h('section.card', null, h('h2', null, `Value of one point, in ${UNITS[report.goal]}`), useful.length
		? table(['Stat', '', '#value', '#margin'], useful.map(weight => h('tr', null, h('td', null, words(weight.stat)), bar(weight.value / top), cell(number(weight.value, 2)), cell(`± ${number(weight.error, 2)}`))))
		: h('p.note', null, 'No stat changes the result more than chance does.'));
}

function pastCard() {
	if (past.length < 2) return null;
	const top = Math.max(...past.map(entry => entry.score));
	return h('section.card', null, h('h2', null, 'This session'), table(['Simulation', '', '#result', ''], past.map(entry => h('tr', null,
		h('td', null, h('input', { type: 'text', value: entry.name, 'aria-label': 'Name of the simulation', oninput: event => { entry.name = event.target.value; } })),
		bar(entry.score / top), cell(`${number(entry.score)} ${entry.unit}`), cell(h('button.quiet', { onclick: () => open(entry) }, 'Open'))))));
}

/** The parts of a request which make the build, if there are any. */
function names({ build, abilities, talents, racials, glyphs }) {
	return build || abilities?.length || talents ? { build, abilities, talents, racials, glyphs } : null;
}

/** Puts a request in the form. */
async function use(wanted) {
	request = complete(wanted);
	rotationText = request.rotation.map(lineText).join('\n');
	ownRotation = Boolean(rotationText);
	$('#weights').checked = Boolean(request.statWeights);
	drawGear();
	drawFight();
	await (names(request) ? readBuild(names(request)) : forget());
}

async function open(entry) {
	await use(entry.request);
	drawResults(entry.report);
}

function detailsCard(report) {
	const plain = value => number(value, value % 1 ? 1 : 0);
	return h('section.card', null, h('h2', null, 'Details'),
		fold('Buffs and debuffs', false, table(['Effect', 'On', '#active'], report.buffs.map(buff => h('tr', null, h('td', null, buff.name), h('td', null, buff.onTarget ? 'enemy' : 'you'), cell(`${number(buff.uptime)}%`))))),
		fold('Resources', false, table(['From', 'Resource', '#a second'], report.resources.map(row => h('tr', null, h('td', null, row.name), h('td', null, words(row.type)), cell(number(row.perSecond, 1)))))),
		fold('Stats', false, table(['Stat', '#character sheet', '#with buffs'], Object.entries(report.stats).map(([name, value]) => h('tr', null, h('td', null, PERCENT[name] ?? words(name)), cell(plain(report.sheet[name] ?? 0)), cell(plain(value)))))),
		report.log ? fold('Combat log', false, h('pre', null, report.log)) : null,
		h('div.row', { style: 'margin-top: 12px' }, copier('Copy the request as JSON', () => JSON.stringify(clean(), null, 1)), copier('Copy the result as JSON', () => JSON.stringify(report, null, 1))));
}

function drawResults(report) {
	if (report.error) {
		$('#results').replaceChildren(h('section.card', null, h('p.error', null, report.error)), pastCard() ?? '');
		return;
	}
	const score = scoreOf(report);
	const others = [
		report.goal !== 'dps' && `${number(report.dps.average)} DPS`, report.goal !== 'hps' && report.hps && `${number(report.hps.average)} HPS`,
		report.damageTaken?.average > 0 && `${number(report.damageTaken.average)} damage taken a second`,
		report.outOfManaSeconds >= 1 && `out of mana for ${number(report.outOfManaSeconds)} of ${number(report.duration)} seconds`,
		report.rotationsTried > 1 && `${number(report.rotationsTried)} combinations tried`,
	].filter(Boolean);
	$('#results').replaceChildren(...[
		h('section.card', null,
			h('div.hero', null, h('strong', null, number(score.average)), h('span', null, `${UNITS[report.goal]} ± ${number(score.error, 1)} · single fights from ${number(score.min)} to ${number(score.max)}`)),
			others.length ? h('p.note', null, others.join(' · ')) : null, report.warnings.map(text => h('p.warning', null, text))),
		rotationCard(report), ...(report.goal === 'hps' ? [sources('Healing', report.healing), sources('Damage', report.damage)] : [sources('Damage', report.damage), sources('Healing', report.healing)]),
		weightsCard(report), pastCard(), detailsCard(report),
	].filter(Boolean));
}

const copier = (label, text) => h('button', { onclick: event => copy(event.currentTarget, text()) }, label);
async function copy(button, text) {
	const label = button.textContent;
	try {
		await navigator.clipboard.writeText(text);
		button.textContent = 'Copied';
		setTimeout(() => { button.textContent = label; }, 1500);
	} catch {
		prompt('Copy this text:', text);
	}
}

async function simulate() {
	if (running) return;
	if (!request.build) {
		drawResults({ error: 'Add a build first: paste a link of the build maker, or search abilities and talents.' });
		return;
	}
	const sent = clean();
	const progress = $('#progress');
	const show = (message, done) => { progress.querySelector('progress').value = done; progress.querySelector('span').textContent = message; };
	const busy = on => { running = on; $('#go').disabled = on; $('#stop').hidden = progress.hidden = !on; };
	busy(true);
	show('Starting', 0);
	const report = await engine.run(sent, show).catch(error => ({ error: error.message }));
	busy(false);
	if (report.error === 'stopped') return;
	if (!report.error) {
		spellNames = ['Cooldowns', ...report.abilitiesForRotation];
		const [best] = report.goal === 'hps' ? report.healing : report.damage;
		past.unshift({ name: `${past.length + 1}. ${best?.name ?? 'Build'}`, score: scoreOf(report).average, unit: UNITS[report.goal], request: sent, report });
		if (ownRotation) drawSetup();
	}
	drawResults(report);
}

// ---------------------------------------------------------------- Start

document.addEventListener('pointermove', event => {
	const text = event.target.closest?.('[data-tip]')?.dataset.tip;
	const tip = $('#tip');
	tip.hidden = !text;
	if (!text) return;
	tip.textContent = text;
	tip.style.left = `${Math.min(event.clientX + 14, innerWidth - tip.offsetWidth - 8)}px`;
	tip.style.top = `${Math.min(event.clientY + 14, innerHeight - tip.offsetHeight - 8)}px`;
});

function drawAll() {
	drawBuild();
	drawFight();
	drawGear();
	drawSetup();
}

async function start() {
	const go = $('#go'), weights = $('#weights');
	try {
		options = await engine.options();
	} catch (error) {
		go.textContent = 'Simulate';
		drawResults({ error: `The simulator did not start: ${error.message}. Open this page through a web server, not as a file.` });
		return;
	}
	examples = await fetch('examples.json').then(response => response.json()).catch(() => ({}));
	everything = listEverything();
	$('#form').append(buildCard, fightCard, gearCard, setupCard);
	drawAll();
	if (/^#(r|json)=/.test(location.hash)) history.replaceState(null, '', location.pathname);
	if (names(request)) await readBuild(names(request));
	weights.checked = Boolean(request.statWeights);
	weights.addEventListener('change', () => { request.statWeights = weights.checked; save(); });
	go.addEventListener('click', simulate);
	$('#stop').addEventListener('click', () => engine.close());
	$('#share').addEventListener('click', event => copy(event.currentTarget, `${location.origin}${location.pathname}#r=${encode(JSON.stringify(clean()))}`));
	$('#ai').addEventListener('click', event => copy(event.currentTarget, `I play on Deus, a classless WoW 3.3.5a server with level 60. Help me simulate and improve this build with Deus Sim.\nRead these instructions first: ${new URL('AI-GUIDE.md', location.href)}\nMy request, as JSON:\n${JSON.stringify(clean(), null, 1)}`));
	$('#reset').addEventListener('click', () => {
		request = complete();
		rotationText = '';
		ownRotation = weights.checked = false;
		opened.clear();
		forget();
		drawAll();
		$('#results').replaceChildren(pastCard() ?? '');
	});
	go.disabled = false;
	go.textContent = 'Simulate';
}
start();
