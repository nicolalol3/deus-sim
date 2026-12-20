package classless

import (
	"fmt"
	"strings"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

type buffSet struct {
	raid       *proto.RaidBuffs
	party      *proto.PartyBuffs
	individual *proto.IndividualBuffs
	debuffs    *proto.Debuffs
}

// Sets fields of a message by name.
func setFields(message protoreflect.Message, values map[string]any, known map[string]bool) {
	fields := message.Descriptor().Fields()
	for i := 0; i < fields.Len(); i++ {
		field := fields.Get(i)
		for name, value := range values {
			if key(name) != key(string(field.Name())) {
				continue
			}
			known[name] = true
			number := 0.0
			switch v := value.(type) {
			case bool:
				if v {
					number = 1
				}
			case float64:
				number = v
			case int:
				number = float64(v)
			}
			switch field.Kind() {
			case protoreflect.BoolKind:
				message.Set(field, protoreflect.ValueOfBool(number > 0))
			case protoreflect.EnumKind:
				if value == true {
					number = 2 // Talented.
				}
				message.Set(field, protoreflect.ValueOfEnum(protoreflect.EnumNumber(min(max(number, 0), 2))))
			case protoreflect.Int32Kind:
				message.Set(field, protoreflect.ValueOfInt32(int32(number)))
			}
		}
	}
}

// Any character can bring any buff on Deus, so a raid has nearly all of them.
var raidPreset = map[string]any{
	"giftOfTheWild": 2, "powerWordFortitude": 2, "strengthOfEarthTotem": 2, "arcaneBrilliance": 1, "divineSpirit": 1, "battleShout": 2,
	"unleashedRage": 1, "leaderOfThePack": 2, "windfuryTotem": 2, "totemOfWrath": 1, "swiftRetribution": 1, "moonkinAura": 2, "wrathOfAirTotem": 1,
	"sanctifiedRetribution": 1, "manaSpringTotem": 2, "bloodlust": 1, "devotionAura": 2,
	"blessingOfKings": 1, "blessingOfMight": 2, "blessingOfWisdom": 2, "vampiricTouch": 1,
	"misery": 1, "faerieFire": 2, "curseOfElements": 1, "heartOfTheCrusader": 1, "improvedScorch": 1, "bloodFrenzy": 1, "mangle": 1, "sunderArmor": 1,
	"judgementOfWisdom": 1, "judgementOfLight": 1, "huntersMark": 2,
}

func (plan *Plan) buffProtos(setup *Setup) (*buffSet, error) {
	buffs := &buffSet{&proto.RaidBuffs{}, &proto.PartyBuffs{}, &proto.IndividualBuffs{}, &proto.Debuffs{}}
	known := map[string]bool{}
	apply := func(values map[string]any) {
		for _, message := range []protoreflect.ProtoMessage{buffs.raid, buffs.party, buffs.individual, buffs.debuffs} {
			setFields(message.ProtoReflect(), values, known)
		}
	}
	switch key(plan.Request.Buffs.Preset) {
	case "", "solo", "none":
	case "raid":
		apply(raidPreset)
	default:
		return nil, fmt.Errorf("unknown buff preset %q: use solo or raid", plan.Request.Buffs.Preset)
	}

	apply(plan.Request.Buffs.Set)
	for name := range plan.Request.Buffs.Set {
		if !known[name] {
			return nil, fmt.Errorf("unknown buff %q", name)
		}
	}

	switch setup.Blessing {
	case "kings":
		buffs.individual.BlessingOfKings = buffs.individual.BlessingOfKings || plan.owns["blessingofkings"]
	case "might":
		buffs.individual.BlessingOfMight = max(buffs.individual.BlessingOfMight,
			core.MakeTristateValue(plan.owns["blessingofmight"], plan.Build.fields["paladin.improved_blessing_of_might"] >= 2))
	case "wisdom":
		buffs.individual.BlessingOfWisdom = max(buffs.individual.BlessingOfWisdom,
			core.MakeTristateValue(plan.owns["blessingofwisdom"], plan.Build.fields["paladin.improved_blessing_of_wisdom"] >= 2))
	}
	return buffs, nil
}

var (
	styles  = map[string]proto.Classless_AttackStyle{"melee": proto.Classless_Melee, "ranged": proto.Classless_Ranged, "caster": proto.Classless_Caster}
	forms   = map[string]proto.Classless_Form{"none": 0, "cat": proto.Classless_Cat, "bear": proto.Classless_Bear, "moonkin": proto.Classless_Moonkin, "shadowform": proto.Classless_Shadowform}
	stances = map[string]proto.Classless_Stance{"none": 0, "battle": proto.Classless_Battle, "defensive": proto.Classless_Defensive, "berserker": proto.Classless_Berserker}
	demons  = map[string]proto.Warlock_Options_Summon{
		"imp": proto.Warlock_Options_Imp, "voidwalker": proto.Warlock_Options_Voidwalker, "succubus": proto.Warlock_Options_Succubus,
		"felhunter": proto.Warlock_Options_Felhunter, "felguard": proto.Warlock_Options_Felguard,
	}
	warlockArmors = map[string]proto.Warlock_Options_Armor{"none": 0, "fel": proto.Warlock_Options_FelArmor, "demon": proto.Warlock_Options_DemonArmor}
	mageArmors    = map[string]proto.Mage_Options_ArmorType{"none": 0, "mage": proto.Mage_Options_MageArmor, "molten": proto.Mage_Options_MoltenArmor}
	seals         = map[string]proto.PaladinSeal{"none": 0, "command": proto.PaladinSeal_Command, "righteousness": proto.PaladinSeal_Righteousness, "wisdom": proto.PaladinSeal_Righteousness}
	paladinAuras  = map[string]proto.PaladinAura{"none": 0, "devotion": proto.PaladinAura_DevotionAura, "retribution": proto.PaladinAura_RetributionAura}
	blessings     = map[string]string{"none": "", "kings": "", "might": "", "wisdom": ""}
	shields       = map[string]proto.ShamanShield{"none": 0, "water": proto.ShamanShield_WaterShield, "lightning": proto.ShamanShield_LightningShield}
	shamanImbues  = map[string]proto.ShamanImbue{"windfury": proto.ShamanImbue_WindfuryWeapon, "flametongue": proto.ShamanImbue_FlametongueWeapon, "frostbrand": proto.ShamanImbue_FrostbrandWeapon}
	warlockStones = map[string]proto.Warlock_Options_WeaponImbue{"firestone": proto.Warlock_Options_GrandFirestone, "spellstone": proto.Warlock_Options_GrandSpellstone}
	poisons       = map[string]proto.Rogue_Options_PoisonImbue{"instant": proto.Rogue_Options_InstantPoison, "deadly": proto.Rogue_Options_DeadlyPoison, "wound": proto.Rogue_Options_WoundPoison}
	earthTotems   = map[string]proto.EarthTotem{"none": 0, "strength": proto.EarthTotem_StrengthOfEarthTotem, "stoneskin": proto.EarthTotem_StoneskinTotem}
	airTotems     = map[string]proto.AirTotem{"none": 0, "windfury": proto.AirTotem_WindfuryTotem, "wrath": proto.AirTotem_WrathOfAirTotem}
	fireTotems    = map[string]proto.FireTotem{"none": 0, "searing": proto.FireTotem_SearingTotem, "magma": proto.FireTotem_MagmaTotem, "wrath": proto.FireTotem_TotemOfWrath, "flametongue": proto.FireTotem_FlametongueTotem}
	waterTotems   = map[string]proto.WaterTotem{"none": 0, "manaspring": proto.WaterTotem_ManaSpringTotem, "healing": proto.WaterTotem_HealingStreamTotem}
)

func pick[T any](what string, options map[string]T, value string, problem *error) T {
	var none T
	if value == "" || key(value) == "none" {
		return none
	}
	if result, ok := options[key(value)]; ok {
		return result
	}
	if *problem == nil {
		names := make([]string, 0, len(options))
		for name := range options {
			names = append(names, name)
		}
		*problem = fmt.Errorf("unknown %s %q: use one of %s", what, value, strings.Join(sorted(names), ", "))
	}
	return none
}

// Turns the pre-fight choices into the options of the character.
func (plan *Plan) options(setup *Setup, gear *Gear) (*proto.Classless_Options, error) {
	build, owns := plan.Build, plan.owns
	var problem error
	options := &proto.Classless_Options{
		Abilities: build.ownedNames(), Racials: build.Racials, Glyphs: build.Glyphs,
		Tank:        setup.Tank || plan.goal == "tps",
		AttackStyle: pick("style", styles, setup.Style, &problem),
		Form:        pick("form", forms, setup.Form, &problem),
		Stance:      pick("stance", stances, setup.Stance, &problem),

		Hunter:  &proto.Hunter_Options{},
		Mage:    &proto.Mage_Options{Armor: pick("mage armor", mageArmors, setup.MageArmor, &problem)},
		Rogue:   &proto.Rogue_Options{},
		Warlock: &proto.Warlock_Options{Armor: pick("warlock armor", warlockArmors, setup.WarlockArmor, &problem)},
		Totems: &proto.ShamanTotems{
			Earth:            pick("earth totem", earthTotems, setup.EarthTotem, &problem),
			Air:              pick("air totem", airTotems, setup.AirTotem, &problem),
			Fire:             pick("fire totem", fireTotems, setup.FireTotem, &problem),
			Water:            pick("water totem", waterTotems, setup.WaterTotem, &problem),
			UseFireElemental: owns["fireelementaltotem"],
		},
		ShamanShield: pick("shield", shields, setup.Shield, &problem),
		Seal:         pick("seal", seals, setup.Seal, &problem),
		UseSeal:      setup.Seal != "" && key(setup.Seal) != "none",
		Aura:         pick("aura", paladinAuras, setup.Aura, &problem),

		InnerFire:         owns["innerfire"],
		RighteousFury:     setup.RighteousFury && owns["righteousfury"],
		BaseMana:          setup.BaseMana,
		ApPerStrength:     setup.APPerStrength,
		ApPerAgility:      setup.APPerAgility,
		RapPerAgility:     setup.RAPPerAgility,
		RapturesPerMinute: setup.RapturesPerMinute,
	}
	pick("blessing", blessings, setup.Blessing, &problem)

	extra := func(name string) { options.Extras = append(options.Extras, name) }
	if owns["darkintent"] {
		extra("darkintent")
	}
	if owns["aspectofthebeast"] && key(setup.Style) == "melee" {
		extra("aspectofthebeast")
	}
	if key(setup.Seal) == "wisdom" {
		extra("sealofwisdom")
	}

	imbue := func(value string, shamanSlot *proto.ShamanImbue, rogueSlot *proto.Rogue_Options_PoisonImbue) {
		if poison, ok := poisons[key(value)]; ok {
			*rogueSlot = poison
		} else if stone, ok := warlockStones[key(value)]; ok {
			options.Warlock.WeaponImbue = stone
		} else if name := key(value); name == "earthliving" || name == "rockbiter" {
			extra(name)
		} else {
			*shamanSlot = pick("weapon imbue", shamanImbues, value, &problem)
		}
	}
	imbue(setup.ImbueMH, &options.ImbueMh, &options.Rogue.MhImbue)
	imbue(setup.ImbueOH, &options.ImbueOh, &options.Rogue.OhImbue)
	if problem != nil {
		return nil, problem
	}

	if gear.AmmoDps != nil && gear.Ranged != nil {
		switch key(gear.Ranged.Type) {
		case "bow", "crossbow", "gun":
			options.AmmoDps = *gear.AmmoDps
		}
	}

	if pet := key(setup.Pet); pet != "" && pet != "none" {
		if demon, ok := demons[pet]; ok {
			options.Warlock.Summon = demon
		} else {
			for id, name := range proto.Hunter_Options_PetType_name {
				if key(name) == pet {
					options.Hunter.PetType = proto.Hunter_Options_PetType(id)
				}
			}
			if options.Hunter.PetType == proto.Hunter_Options_PetNone {
				return nil, fmt.Errorf("unknown pet %q: use a demon (imp, felguard, ...) or a hunter pet family (cat, wolf, ...)", setup.Pet)
			}
			options.Hunter.PetUptime = 1
			options.Hunter.PetTalents = petTalents(setup.PetTalents)
		}
	}

	for i := range gear.Effects {
		effect, err := gear.Effects[i].toProto(build)
		if err != nil {
			return nil, err
		}
		options.ItemEffects = append(options.ItemEffects, effect)
	}
	for _, name := range plan.Request.Consumables {
		options.ManaPotion = options.ManaPotion || key(name) == "majormanapotion"
		options.RagePotion = options.RagePotion || key(name) == "mightyragepotion"
	}
	return options, nil
}

// The 11 points of a level 60 pet. The build maker does not show them.
var defaultPetTalents = []string{"Cobra Reflexes 2", "Spiked Collar 3", "Spiders Bite 3", "Rabid", "Call of the Wild", "Culling the Herd 1"}

func petTalents(names []string) *proto.HunterPetTalents {
	talents := &proto.HunterPetTalents{}
	if len(names) == 0 {
		names = defaultPetTalents
	}
	values := map[string]any{}
	for _, name := range names {
		points := 1
		if cut := strings.LastIndex(name, " "); cut > 0 {
			if _, err := fmt.Sscan(name[cut+1:], &points); err == nil {
				name = name[:cut]
			}
		}
		values[name] = points
	}
	setFields(talents.ProtoReflect(), values, map[string]bool{})
	return talents
}
