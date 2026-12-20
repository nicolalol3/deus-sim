# Deus Sim

A combat simulator for the classless World of Warcraft 3.3.5a server [Deus](https://deuswow.com), at level 60. Paste a link of the build maker, or pick abilities and talents of any class, and get damage, healing or threat, the best rotation, and the value of each stat.

**[Open the simulator](https://nicolalol3.github.io/deus-sim/)**

It is a fork of [WoWSims WotLK](https://github.com/wowsims/wotlk), changed so that one character can have the abilities, talents, racials and glyphs of all nine classes, with the numbers and the custom abilities of Deus.

- **Any build.** Casters, melee, ranged, tanks, healers, pets and every mix of them.
- **Finds the rotation.** Hundreds of priority lists, forms, pets, totems, seals and weapon imbues are tried. You can also write your own list.
- **Your gear.** Typical raid gear, the totals of your items, or the numbers of your character sheet, with trinkets, procs and consumables.
- **Your fight.** Duration, enemies, boss type, and each buff of the raid.
- **On your computer.** The page has no server and sends nothing.

## Use it

**In the browser:** https://nicolalol3.github.io/deus-sim/. To run the page from your own copy, it must come from a web server. With [Node](https://nodejs.org) 18 or later:

```sh
cd web
node serve.js
```

and open http://localhost:8060.

**From the command line**, with Node:

```sh
cd web
node sim.mjs --text '{"build": "https://deuswow.com/builds?b=60~..."}'
```

**With an AI assistant.** Give it [web/AI-GUIDE.md](web/AI-GUIDE.md), which explains the requests, the answers and how to improve a build. An assistant that can run programs, such as Claude Code, can do everything on its own from a copy of this repository. With the others, the button *Copy for an AI* of the page copies your request with the instructions, and you can paste the request that they write in the first field of the page.

## How much to trust it

Coefficients, talents and changes come from the public tooltips and changelog of Deus. Some values are not public and are estimates, such as base mana and the damage of some summoned creatures; they are listed at the end of [the guide](web/AI-GUIDE.md#what-is-uncertain). Compare builds with each other more than with a damage meter, and please open an issue with a combat log when an ability is wrong.

The results were compared with 32 boss kills of the public raid logs of Deus (December 2026). The builds and the gear of those players are not known exactly, so this shows that the numbers are plausible, not that they are exact:

- The middle player fight did about 1000 damage per second, the best ones 2000 to 4000, often against more than one enemy. The example builds do 900 to 1450 against one enemy with every raid buff.
- The average hit of most direct spells is 0.6 to 1 times the one of the logs, where the best casters have better gear and up to twice the critical strikes of the example gear. Most weapon abilities are 1 to 1.5 times.
- Pets without talents hit in the logs as much as they do here without raid buffs. The `raid` preset gives every buff to the pet too, so for pet builds it is the best case.

Not affiliated with Deus, WoWSims or Blizzard Entertainment.

## Change it

You need [Go](https://go.dev) 1.24 or later.

```sh
go test ./...        # simulates every example and every talent and ability
./build.sh           # compiles web/deussim.wasm.gz, used by the page and by sim.mjs
go build ./cmd/deussim   # the same as sim.mjs as a program, about twice as fast
```

| Folder | Content |
|---|---|
| `sim/classless` | The classless character, Deus abilities and rules, reading of requests, search for the rotation |
| `sim/<class>` | Abilities and talents of each class, at level 60 |
| `sim/core` | The engine of WoWSims |
| `sim/classless/catalogue.json` | Abilities, talents, racials and glyphs of the build maker |
| `cmd` | Command line and WebAssembly programs |
| `web` | The page, `sim.mjs`, the guide for AI assistants and the example builds |

After a change of the `proto` files: `protoc -I=./proto --go_out=./sim/core ./proto/*.proto`.

## Licence

MIT, as WoWSims. See [LICENSE](LICENSE).
