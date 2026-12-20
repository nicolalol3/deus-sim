# Deus Sim: guide for AI assistants

Deus Sim simulates fights of the *classless* World of Warcraft 3.3.5a server Deus, at level 60: one character can learn abilities, talents, racials and glyphs of every class. You give it a build as JSON and it answers with damage, healing or threat, the best rotation it found, and what each ability did.

Use it instead of guessing. The numbers of Deus differ from the ones of the original game and from what you remember of level 80.

## Running it

It needs only Node 18 or later. In the `web` folder:

```sh
node sim.mjs request.json            # a request in a file
node sim.mjs - < request.json        # or from the standard input
node sim.mjs --text request.json     # a short summary instead of JSON
node sim.mjs --build request.json    # only reads the build: cost, link, choices, warnings
node sim.mjs --options               # everything a request can use (280 KB: save it to a file and search it)
```

A request without a rotation takes 5 to 20 seconds, because hundreds of rotations are tried. With a rotation it takes 1 to 3. The exit code is 1 when the answer has an `error`.

In JavaScript: `import { Engine } from './engine.js'; const engine = new Engine(); await engine.run(request); engine.close()`. Keep one `Engine` for many requests, and run them one after the other: each one already uses every core.

**If you cannot run programs**, write the request and let the user paste it in the first field of the web page. The page also opens a request from a link ending in `#json=` followed by the JSON, URL-encoded. Never present numbers that you did not get from the simulator.

## Smallest requests

```json
{ "build": "https://deuswow.com/builds?b=60~..." }
```

```json
{
  "abilities": ["Fireball", "Scorch", "Molten Armor"],
  "talents": { "Mage: Ignite": 5, "Mage: Living Bomb": 1, "Warlock: Ruin": 2 },
  "glyphs": ["Glyph of Fireball"],
  "buffs": { "preset": "raid" }
}
```

`examples.json` has 28 complete builds, one for each classic way to play.

## The build

| Field | Meaning |
|---|---|
| `build` | Link of the Deus build maker. Everything below is added to it. |
| `abilities` | Names, as in `--options` under `catalogue.trees[].spells`. The highest rank of level 60 is used. |
| `talents` | `"Class: Talent": points`. The class is needed, since some names exist in more classes. An ability that comes from a talent (Living Bomb, Bloodthirst, Metamorphosis) goes here. |
| `racials`, `glyphs` | Names, as in `catalogue.racials` and `catalogue.glyphs`. |

Rules of a level 60 build:

- At most **60 AE and 51 TE**. Answers have the cost in `build.ae` and `build.te`, and a warning when it is too much. In `--options` the `ae` of spells and talents is doubled: divide it by 2. `te` is the cost of each point.
- One racial for each `category` (1 active, 2 passive, 3 weapon, 4 profession), and three glyphs of each `kind` (prime, major, minor). The simulator does not check these two.
- Talents have no requirement of points spent in their tree. For anything else, the build maker decides: ask the user to open `link` from the answer and confirm that it is accepted.

Read `warnings` every time. "Not simulated: X" means that X adds nothing to the result, not that it is useless in the game.

## The other fields

Everything is optional.

| Field | Values |
|---|---|
| `goal` | `"dps"` (default), `"hps"`, `"tps"` (threat, for tanks) |
| `fight` | `duration` 300 (seconds), `variation` 0, `targets` 1, `level` 63, `armor` 3731, `type` (`"undead"`, `"demon"`, ...), `resistance`, `execute20`, `execute25`, `execute35` (percent of the fight below that health); for tanks `bossDamage` 1800, `bossSpeed` 2, `healingHps` |
| `buffs` | `preset`: `"solo"` (default, only your own) or `"raid"`; `set`: changes such as `{"bloodlust": false, "battleShout": 2}`, where 2 means improved by talents. Names are in `--options` under `buffs`. |
| `consumables` | Names, in `--options` under `consumables` |
| `gear` | See below. Without it, typical raid gear of level 60 is chosen from the build. |
| `setup` | Choices before the fight. What you leave out is chosen by the simulator. See below. |
| `rotation` | Priority list. Leave it out to let the simulator find it. |
| `iterations` | Fights to simulate, 500 |
| `search` | `"quick"`, `"normal"`, `"thorough"` |
| `statWeights` | `true` adds the value of one point of each stat |
| `log` | `true` adds the combat log of one fight |
| `seed` | Number; the same request with the same seed gives the same answer |

### Gear

```json
{
  "gear": {
    "preset": "caster",
    "stats": { "spellPower": 450, "hitRating": 24 },
    "mainHand": { "type": "sword", "min": 59, "max": 110, "speed": 2.4 },
    "effects": [
      { "name": "Trinket", "trigger": "use", "stats": { "spellPower": 130 }, "duration": 20, "cooldown": 120 },
      { "name": "Weapon proc", "trigger": "hit", "ppm": 1, "damage": [60, 90], "school": "fire" }
    ]
  }
}
```

- `preset`: `caster`, `healer`, `melee` (dual wield), `melee2h`, `ranged`, `tank`. The other fields replace its values.
- `stats` are the totals **from items and enchants**: `strength agility stamina intellect spirit spellPower attackPower hitRating critRating hasteRating expertiseRating armorPenetrationRating mp5 armor defenseRating dodgeRating parryRating blockRating blockValue`.
- `"mode": "sheet"` instead takes what the **character sheet** shows, with the talents of the build and without buffs. It also accepts `rangedAttackPower`, `health`, `mana` and, in percent, `meleeHit spellHit meleeCrit spellCrit`. Give the weapons too: nothing is taken from a preset.
- Weapon types: `sword axe mace dagger fist staff polearm`, `shield` and `offhand` for the off hand, `bow crossbow gun thrown wand` for `ranged`. Add `"twoHand": true` to a two-handed sword, axe or mace. `ammoDps` is the damage per second of the ammunition.
- `effects` have a `trigger` (`use hit weaponCrit spell spellCrit heal cast`), then `chance` in percent or `ppm`, `cooldown`, and what they do: `stats` with `duration` and `maxStacks`, `damage` with `school`, `mana`, `extraAttacks`.

Useful at level 60: 1% is 14 critical strike rating, 10 melee hit rating, 8 spell hit rating, 10 haste rating. Against a boss, spells miss 17% and attacks from behind 9% without hit (dual wield 28%).

### Setup

`style` (`melee`, `ranged`, `caster`), `form` (`cat bear moonkin shadowform none`), `stance` (`battle defensive berserker`), `pet` (`imp felguard felhunter succubus` or a hunter family such as `cat wolf raptor`), `petTalents` (`["Cobra Reflexes 2", "Rabid"]`), `seal`, `aura`, `blessing`, `shield`, `warlockArmor`, `mageArmor`, `imbueMH`, `imbueOH`, `earthTotem`, `airTotem`, `fireTotem`, `waterTotem`, `tank` (the boss attacks the character), `righteousFury`, `reaction` (milliseconds, 100), `baseMana` (1400).

`node sim.mjs --build` lists under `choices` what the build allows.

### Rotation

One ability on each line, the most important first. At every moment the first line that can be used is used.

```json
{
  "rotation": [
    "Combustion if missing",
    "Living Bomb if missing and spread=3",
    "Pyroblast if instant",
    "Evocation if mana<20",
    "Cooldowns",
    "Scorch if debuff:Improved Scorch and targets<2 or time<5",
    "Fireball"
  ]
}
```

`Cooldowns` uses every cooldown without a line of its own. Conditions can be joined with `and` and `or`; `and` is stronger.

| Condition | True when |
|---|---|
| `missing`, `missing<3` | the effect of this ability is not active, or ends within 3 seconds |
| `active`, `remaining<5`, `stacks<5` | about the effect of this ability |
| `stacks:Arcane Blast>=3`, `remaining:Slice and Dice<2` | the same for another effect |
| `buff:Clearcasting`, `nobuff:Metamorphosis` | you have an effect, or not |
| `debuff:Sunder Armor`, `nodebuff:Faerie Fire` | the enemy has it, or not |
| `dot:Immolate`, `nodot:Immolate`, `dot:Immolate<3` | your damage over time of another ability |
| `ready:Bestial Wrath`, `cooldown:Bestial Wrath>20` | state of another ability |
| `instant`, `casttime<1.5` | cast time of this ability now |
| `cp>=4`, `rage>50`, `energy<40`, `mana<30`, `health<50` | resources; mana and health in percent |
| `execute20`, `execute25`, `execute35` | the enemy is below that health |
| `targets>2`, `time<10`, `timeleft>15` | number of enemies, seconds since the start, seconds to the end |
| `spread=3` | not a condition: keeps the effect on 3 enemies, or a heal over time on 3 allies. Add it with `and`. |

The names that can be used are in `abilitiesForRotation` of every answer, and in the error when one is wrong. For rotations which this format cannot express, `apl` takes a complete rotation in the WoWSims format.

## The answer

| Field | Meaning |
|---|---|
| `error` | Only when something is wrong. It says what, and often what is accepted. |
| `dps`, `hps`, `threat`, `damageTaken` | `average`, `error` (95% margin of the average), `spread`, `min`, `max`. `goal` says which one was maximised. |
| `damage`, `healing` | For each ability: `perSecond`, `share` in percent, `casts` in a fight, `averageHit`, `crit`, `miss`; `source` is `Player` or the name of the pet |
| `rotation`, `setup`, `gear` | What was used. Copy them in the next request to keep them fixed. |
| `buffs` | `uptime` in percent; `onTarget` for the ones on the enemy |
| `resources` | What gives and spends mana, rage and energy, per second |
| `outOfManaSeconds` | Time without enough mana to cast, in each fight |
| `stats`, `sheet` | Stats with the buffs of the fight, and as the character sheet shows them |
| `statWeights` | `value` of one point. Ignore the ones smaller than their `error`. |
| `build`, `link`, `warnings` | The build as it was read, its cost, its link, and what was not simulated |

## How to improve a build

1. Ask what is not clear: solo or raid, one enemy or many, gear (a screenshot of the character sheet is enough), abilities that the user wants to keep.
2. Simulate the build as it is, in the conditions of the user. Read `warnings`, `damage` and `outOfManaSeconds`: they show what carries the build and what limits it.
3. Find candidates in `--options`: search talents and glyphs for the school, the class and the abilities that do most of the damage, in **every** class. Effects that apply to "all spells", "Fire damage" or "critical strikes" work also with abilities of another class. Names say little: the tooltip is at `https://deuswow.com/api/tooltip/spell/<id>`, with the id in `--options`; glyphs have a `desc`.
4. Change **one thing at a time** and compare. For a first look use `"search": "quick"`. To test a talent, remove it and see what is lost: what costs little is where the points can come from.
5. A difference is real only if it is larger than the two `error` values together. The search for the rotation adds about 1% of noise, so for small differences give both builds the same `rotation` and `setup` with `"iterations": 3000`, or use `"search": "thorough"` for both.
6. Check the final build with the normal search, within 60 AE and 51 TE, and give the user `link`, the result before and after in the same conditions, the rotation, and the warnings.

Common mistakes:

- Comparing a `solo` result with a `raid` one, or different gear.
- Reading damage of a raid log as one enemy: logs often include many enemies.
- Filling the build with abilities of different kinds. Only one thing can be cast at a time; damage over time, pets, procs, buffs and cooldowns add up.
- Forgetting mana. A caster who is out of mana for half of the fight gains more from mana than from spell power.
- Trusting small differences between builds that depend on estimates (below).

## What is uncertain

The damage, talents and changes of Deus come from its public tooltips and changelog. These values are estimates, because the server does not show them:

- base health and base mana of a classless character (`setup.baseMana`), and how much attack power agility and strength give in each form
- damage of summoned creatures: spirit wolves, infernal, fire elemental, mirror images, water elemental, shadowfiend, and the melee hits of demons
- attack power part of poisons, and talents of hunter pets
- the `raid` preset is a raid with every buff, on the pet too; real raids have fewer, and logs show pets that get almost none. For pet builds, look at the `solo` result as well
- healing: five allies always need healing, so nothing is wasted. Use it to compare, not as a promise.

Not simulated: movement, interrupts, stealth openers, crowd control, player versus player, and the items marked in `warnings`. Dark Intent gives only its 3% haste.

When the user has a damage meter or a combat log, compare it with the answer: if an ability hits for a different amount in the game, say so and trust the game.
