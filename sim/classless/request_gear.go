package classless

import (
	"fmt"
	"strings"
	"sync"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
)

type Weapon struct {
	Type    string  `json:"type"` // sword, axe, mace, dagger, fist, staff, polearm, shield, offhand, bow, crossbow, gun, thrown, wand
	TwoHand bool    `json:"twoHand,omitempty"`
	Min     float64 `json:"min,omitempty"`
	Max     float64 `json:"max,omitempty"`
	Speed   float64 `json:"speed,omitempty"`
}

func (weapon *Weapon) isTwoHand() bool {
	return weapon != nil && (weapon.TwoHand || key(weapon.Type) == "staff" || key(weapon.Type) == "polearm")
}

type Gear struct {
	// One of the example sets: caster, healer, melee, melee2h, ranged, tank. The fields below replace its values.
	Preset string `json:"preset"`
	// "items": Stats is the sum of what the items give. "sheet": Stats is what the character sheet shows without buffs.
	Mode     string             `json:"mode"`
	Stats    map[string]float64 `json:"stats"`
	MainHand *Weapon            `json:"mainHand"`
	OffHand  *Weapon            `json:"offHand"`
	Ranged   *Weapon            `json:"ranged"`
	AmmoDps  *float64           `json:"ammoDps"`
	Effects  []Effect           `json:"effects"`
}

// Effect is a trinket, enchant, set bonus or rune.
type Effect struct {
	Name         string             `json:"name"`
	Trigger      string             `json:"trigger"` // use, hit, weaponCrit, spell, spellCrit, heal, cast
	Stats        map[string]float64 `json:"stats"`
	Duration     float64            `json:"duration"`
	MaxStacks    int32              `json:"maxStacks"`
	Cooldown     float64            `json:"cooldown"`
	Chance       float64            `json:"chance"` // In percent.
	PPM          float64            `json:"ppm"`
	Damage       []float64          `json:"damage"` // Minimum and maximum.
	School       string             `json:"school"`
	Mana         float64            `json:"mana"`
	ExtraAttacks int32              `json:"extraAttacks"`
}

// Each name changes one or more stats, for example critical strike rating counts for everything.
var statNames = map[string][]stats.Stat{
	"strength": {stats.Strength}, "agility": {stats.Agility}, "stamina": {stats.Stamina}, "intellect": {stats.Intellect}, "spirit": {stats.Spirit},
	"spellpower": {stats.SpellPower}, "attackpower": {stats.AttackPower, stats.RangedAttackPower},
	"meleeattackpower": {stats.AttackPower}, "rangedattackpower": {stats.RangedAttackPower},
	"hitrating": {stats.MeleeHit, stats.SpellHit}, "critrating": {stats.MeleeCrit, stats.SpellCrit}, "hasterating": {stats.MeleeHaste, stats.SpellHaste},
	"spellhitrating": {stats.SpellHit}, "meleehitrating": {stats.MeleeHit}, "spellcritrating": {stats.SpellCrit}, "meleecritrating": {stats.MeleeCrit},
	"expertiserating": {stats.Expertise}, "armorpenetrationrating": {stats.ArmorPenetration}, "spellpenetration": {stats.SpellPenetration},
	"mp5": {stats.MP5}, "mana": {stats.Mana}, "health": {stats.Health}, "armor": {stats.Armor}, "bonusarmor": {stats.BonusArmor},
	"defenserating": {stats.Defense}, "dodgerating": {stats.Dodge}, "parryrating": {stats.Parry}, "blockrating": {stats.Block}, "blockvalue": {stats.BlockValue},
	"resiliencerating": {stats.Resilience},
}

// Percentages shown by the character sheet.
var percentNames = map[string]struct {
	stat  stats.Stat
	scale float64
}{
	"meleecrit": {stats.MeleeCrit, core.CritRatingPerCritChance}, "spellcrit": {stats.SpellCrit, core.CritRatingPerCritChance},
	"meleehit": {stats.MeleeHit, core.MeleeHitRatingPerHitChance}, "spellhit": {stats.SpellHit, core.SpellHitRatingPerHitChance},
}

var statAliases = map[string]string{
	"str": "strength", "agi": "agility", "sta": "stamina", "int": "intellect", "spi": "spirit", "sp": "spellpower", "spelldamage": "spellpower", "ap": "attackpower",
	"rap": "rangedattackpower", "hit": "hitrating", "crit": "critrating", "haste": "hasterating", "expertise": "expertiserating", "arp": "armorpenetrationrating",
	"armorpenetration": "armorpenetrationrating", "manaper5": "mp5", "defense": "defenserating", "dodge": "dodgerating", "parry": "parryrating", "block": "blockrating",
}

func normalStats(values map[string]float64) map[string]float64 {
	list := map[string]float64{}
	for name, value := range values {
		name = key(name)
		if full, ok := statAliases[name]; ok {
			name = full
		}
		list[name] += value
	}
	return list
}

func statList(values map[string]float64, warn func(format string, args ...any)) stats.Stats {
	var list stats.Stats
	for name, value := range normalStats(values) {
		if targets, ok := statNames[key(name)]; ok {
			for _, stat := range targets {
				list[stat] += value
			}
		} else if percent, ok := percentNames[key(name)]; ok {
			list[percent.stat] += value * percent.scale
		} else {
			warn("Unknown stat: %s", name)
		}
	}
	return list
}

// Level 60 sets, with the average stats of real characters (item level 60).
var gearPresets = map[string]Gear{
	"caster": {
		Stats:    map[string]float64{"intellect": 130, "stamina": 120, "spirit": 80, "spellPower": 400, "hitRating": 16, "critRating": 45, "mp5": 10, "armor": 900},
		MainHand: &Weapon{Type: "sword", Min: 59, Max: 110, Speed: 2.4}, OffHand: &Weapon{Type: "offhand"}, Ranged: &Weapon{Type: "wand", Min: 73, Max: 136, Speed: 1.7},
	},
	"healer": {
		Stats:    map[string]float64{"intellect": 180, "stamina": 120, "spirit": 120, "spellPower": 420, "critRating": 40, "mp5": 25, "armor": 900},
		MainHand: &Weapon{Type: "mace", Min: 69, Max: 129, Speed: 2.4}, OffHand: &Weapon{Type: "offhand"}, Ranged: &Weapon{Type: "wand", Min: 73, Max: 136, Speed: 1.7},
	},
	"melee": {
		Stats: map[string]float64{"strength": 90, "agility": 80, "stamina": 110, "intellect": 25, "spirit": 20, "attackPower": 230, "hitRating": 50, "critRating": 80,
			"expertiseRating": 6, "armorPenetrationRating": 20, "armor": 2200},
		MainHand: &Weapon{Type: "sword", Min: 81, Max: 151, Speed: 2.8}, OffHand: &Weapon{Type: "sword", Min: 73, Max: 136, Speed: 2.4}, Ranged: &Weapon{Type: "bow", Min: 59, Max: 111, Speed: 2.2},
	},
	"melee2h": {
		Stats: map[string]float64{"strength": 95, "agility": 80, "stamina": 115, "intellect": 25, "spirit": 20, "attackPower": 230, "hitRating": 50, "critRating": 80,
			"expertiseRating": 6, "armorPenetrationRating": 20, "armor": 2200},
		MainHand: &Weapon{Type: "sword", TwoHand: true, Min: 176, Max: 264, Speed: 3.4}, Ranged: &Weapon{Type: "bow", Min: 59, Max: 111, Speed: 2.2},
	},
	"ranged": {
		Stats:    map[string]float64{"agility": 180, "stamina": 120, "intellect": 50, "spirit": 25, "attackPower": 190, "hitRating": 50, "critRating": 70, "armor": 2000},
		MainHand: &Weapon{Type: "sword", TwoHand: true, Min: 176, Max: 264, Speed: 3.4}, Ranged: &Weapon{Type: "bow", Min: 107, Max: 199, Speed: 2.9}, AmmoDps: ptr(6.7),
	},
	"tank": {
		Stats: map[string]float64{"strength": 95, "agility": 90, "stamina": 195, "attackPower": 110, "hitRating": 20, "critRating": 35, "defenseRating": 40, "dodgeRating": 20,
			"parryRating": 30, "expertiseRating": 6, "blockValue": 60, "armor": 5600},
		MainHand: &Weapon{Type: "sword", Min: 81, Max: 151, Speed: 2.8}, OffHand: &Weapon{Type: "shield"}, Ranged: &Weapon{Type: "bow", Min: 59, Max: 111, Speed: 2.2},
	},
}

// What a naked level 60 character has. Deus does not publish it: this is an estimate.
var defaultBaseStats = map[string]float64{"strength": 62, "agility": 65, "stamina": 69, "intellect": 100, "spirit": 113, "health": 1483}

// Consumables which were in the game at level 60, with the values of the Deus item tooltips.
var consumables = map[string]map[string]float64{
	"Flask of Supreme Power": {"spellPower": 70}, "Flask of Distilled Wisdom": {"intellect": 65}, "Flask of the Titans": {"health": 400},
	"Elixir of the Mongoose": {"agility": 25, "critRating": 10}, "Greater Arcane Elixir": {"spellPower": 35, "critRating": 10},
	"Elixir of Giants": {"strength": 25}, "Elixir of Greater Firepower": {"spellPower": 40}, "Juju Might": {"attackPower": 40}, "Juju Power": {"strength": 30},
	"Winterfall Firewater": {"attackPower": 35}, "Mageblood Elixir": {"mp5": 15},
	"Smoked Desert Dumplings": {"strength": 20}, "Blessed Sunfruit": {"strength": 10}, "Grilled Squid": {"agility": 10}, "Runn Tum Tuber Surprise": {"intellect": 10},
	"Nightfin Soup": {"mp5": 10}, "Dirge's Kickin' Chimaerok Chops": {"stamina": 25},
	"Brilliant Wizard Oil": {"spellPower": 36, "critRating": 14}, "Brilliant Mana Oil": {"mp5": 12, "spellPower": 13}, "Elemental Sharpening Stone": {"meleeCritRating": 28},
	"Major Mana Potion": {}, "Mighty Rage Potion": {},
}

func (plan *Plan) consumableStats() (stats.Stats, error) {
	var total stats.Stats
	for _, name := range plan.Request.Consumables {
		found := false
		for known, bonus := range consumables {
			if key(known) == key(name) {
				total = total.Add(statList(bonus, plan.Build.warn))
				found = true
			}
		}
		if !found {
			return total, fmt.Errorf("unknown consumable %q", name)
		}
	}
	return total, nil
}

var weaponTypes = map[string]proto.WeaponType{
	"axe": proto.WeaponType_WeaponTypeAxe, "dagger": proto.WeaponType_WeaponTypeDagger, "fist": proto.WeaponType_WeaponTypeFist, "mace": proto.WeaponType_WeaponTypeMace,
	"offhand": proto.WeaponType_WeaponTypeOffHand, "polearm": proto.WeaponType_WeaponTypePolearm, "shield": proto.WeaponType_WeaponTypeShield,
	"staff": proto.WeaponType_WeaponTypeStaff, "sword": proto.WeaponType_WeaponTypeSword,
}
var rangedTypes = map[string]proto.RangedWeaponType{
	"bow": proto.RangedWeaponType_RangedWeaponTypeBow, "crossbow": proto.RangedWeaponType_RangedWeaponTypeCrossbow, "gun": proto.RangedWeaponType_RangedWeaponTypeGun,
	"thrown": proto.RangedWeaponType_RangedWeaponTypeThrown, "wand": proto.RangedWeaponType_RangedWeaponTypeWand,
}

var (
	weaponIDs   = map[string]int32{}
	weaponMutex sync.Mutex
)

// Registers a weapon in the item database, once for each different one.
func weaponItem(weapon *Weapon, slot proto.ItemSlot) (*proto.ItemSpec, error) {
	if weapon == nil || weapon.Type == "" || key(weapon.Type) == "none" {
		return &proto.ItemSpec{}, nil
	}
	item := &proto.SimItem{
		Name: weapon.Type, Type: proto.ItemType_ItemTypeWeapon, Stats: make([]float64, stats.Len),
		WeaponDamageMin: weapon.Min, WeaponDamageMax: max(weapon.Max, weapon.Min), WeaponSpeed: weapon.Speed,
	}
	kind := key(weapon.Type)
	if slot == proto.ItemSlot_ItemSlotRanged {
		ranged, ok := rangedTypes[kind]
		if !ok {
			return nil, fmt.Errorf("unknown ranged weapon type %q", weapon.Type)
		}
		item.Type, item.RangedWeaponType = proto.ItemType_ItemTypeRanged, ranged
	} else {
		weaponType, ok := weaponTypes[kind]
		if !ok {
			return nil, fmt.Errorf("unknown weapon type %q", weapon.Type)
		}
		item.WeaponType = weaponType
		switch {
		case weapon.isTwoHand():
			item.HandType = proto.HandType_HandTypeTwoHand
		case kind == "shield" || kind == "offhand":
			item.HandType = proto.HandType_HandTypeOffHand
		default:
			item.HandType = proto.HandType_HandTypeOneHand
		}
	}
	if kind == "shield" || kind == "offhand" {
		item.WeaponDamageMin, item.WeaponDamageMax, item.WeaponSpeed = 0, 0, 0
	} else if item.WeaponSpeed <= 0 || item.WeaponDamageMax <= 0 {
		return nil, fmt.Errorf("the %s needs its minimum damage, maximum damage and speed", weapon.Type)
	}

	weaponMutex.Lock()
	defer weaponMutex.Unlock()
	content := fmt.Sprint(kind, slot == proto.ItemSlot_ItemSlotRanged, weapon.isTwoHand(), item.WeaponDamageMin, item.WeaponDamageMax, item.WeaponSpeed)
	id, ok := weaponIDs[content]
	if !ok {
		id = 90000000 + int32(len(weaponIDs))
		weaponIDs[content] = id
		item.Id = id
		core.AddToDatabase(&proto.SimDatabase{Items: []*proto.SimItem{item}})
	}
	return &proto.ItemSpec{Id: id}, nil
}

func (gear *Gear) items() (*proto.EquipmentSpec, error) {
	items := make([]*proto.ItemSpec, proto.ItemSlot_ItemSlotRanged+1)
	for i := range items {
		items[i] = &proto.ItemSpec{}
	}
	for slot, weapon := range map[proto.ItemSlot]*Weapon{
		proto.ItemSlot_ItemSlotMainHand: gear.MainHand, proto.ItemSlot_ItemSlotOffHand: gear.OffHand, proto.ItemSlot_ItemSlotRanged: gear.Ranged,
	} {
		item, err := weaponItem(weapon, slot)
		if err != nil {
			return nil, err
		}
		items[slot] = item
	}
	return &proto.EquipmentSpec{Items: items}, nil
}

func (plan *Plan) prefersTwoHand() bool {
	for _, name := range []string{"warrior.two_handed_weapon_specialization", "paladin.two_handed_weapon_specialization", "warrior.poleaxe_specialization"} {
		if plan.Build.fields[name] > 0 {
			return true
		}
	}
	return false
}

// Example gear for a way of fighting, used when the request gives none.
func (plan *Plan) presetFor(setup *Setup) string {
	switch {
	case plan.goal == "hps":
		return "healer"
	case plan.goal == "tps" || setup.Tank:
		return "tank"
	case setup.Style == "ranged":
		return "ranged"
	case setup.Style == "melee" && plan.prefersTwoHand():
		return "melee2h"
	case setup.Style == "melee":
		return "melee"
	}
	return "caster"
}

func (plan *Plan) givesGear() bool {
	gear := &plan.Request.Gear
	return len(gear.Stats) > 0 || gear.MainHand != nil || gear.Ranged != nil
}

func (plan *Plan) resolveGear(setup *Setup) (*Gear, error) {
	gear := plan.Request.Gear // Copy.
	preset := key(gear.Preset)
	if preset != "" || !plan.givesGear() {
		if preset == "" || preset == "auto" {
			preset = plan.presetFor(setup)
		}
		base, ok := gearPresets[preset]
		if !ok {
			return nil, fmt.Errorf("unknown gear preset %q: use caster, healer, melee, melee2h, ranged or tank", gear.Preset)
		}
		gear.Preset = preset
		gear.Mode = "items"
		changed := map[string]bool{}
		for name := range gear.Stats {
			changed[key(name)] = true
		}
		values := map[string]float64{}
		for name, value := range gear.Stats {
			values[name] = value
		}
		for name, value := range base.Stats {
			if !changed[key(name)] {
				values[name] = value
			}
		}
		gear.Stats = values
		if gear.MainHand == nil {
			gear.MainHand = base.MainHand
		}
		if gear.OffHand == nil && !gear.MainHand.isTwoHand() {
			gear.OffHand = base.OffHand
		}
		if gear.Ranged == nil {
			gear.Ranged = base.Ranged
		}
		if gear.AmmoDps == nil {
			gear.AmmoDps = base.AmmoDps
		}
	}
	if gear.MainHand.isTwoHand() && plan.Build.fields["warrior.titans_grip"] == 0 {
		gear.OffHand = nil
	}
	if gear.Mode == "" {
		gear.Mode = "items"
	}
	return &gear, nil
}

var triggers = map[string]proto.Classless_ItemEffect_Trigger{
	"": proto.Classless_ItemEffect_Use, "use": proto.Classless_ItemEffect_Use, "hit": proto.Classless_ItemEffect_Hit, "weaponcrit": proto.Classless_ItemEffect_WeaponCrit,
	"spell": proto.Classless_ItemEffect_Spell, "spellcrit": proto.Classless_ItemEffect_SpellCrit, "heal": proto.Classless_ItemEffect_Heal, "cast": proto.Classless_ItemEffect_Cast,
}

func (effect *Effect) toProto(build *Build) (*proto.Classless_ItemEffect, error) {
	trigger, ok := triggers[key(effect.Trigger)]
	if !ok {
		return nil, fmt.Errorf("unknown trigger %q of the item effect %q", effect.Trigger, effect.Name)
	}
	result := &proto.Classless_ItemEffect{
		Name: effect.Name, Trigger: trigger, Duration: effect.Duration, MaxStacks: effect.MaxStacks, Cooldown: effect.Cooldown,
		Chance: effect.Chance / 100, Ppm: effect.PPM, Mana: effect.Mana, ExtraAttacks: effect.ExtraAttacks,
	}
	if result.Name == "" {
		result.Name = "Item effect"
	}
	if len(effect.Stats) > 0 {
		result.Stats = statList(effect.Stats, build.warn).ToFloatArray()
		if effect.Duration <= 0 {
			return nil, fmt.Errorf("the item effect %q needs a duration", effect.Name)
		}
	}
	if len(effect.Damage) > 0 {
		result.DamageMin, result.DamageMax = effect.Damage[0], effect.Damage[len(effect.Damage)-1]
		for name, school := range proto.SpellSchool_value {
			if strings.EqualFold(name, "SpellSchool"+effect.School) {
				result.School = proto.SpellSchool(school)
			}
		}
	}
	return result, nil
}
