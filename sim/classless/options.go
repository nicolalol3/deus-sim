package classless

import (
	"maps"
	"slices"

	"github.com/wowsims/wotlk/sim/core/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// Options lists every value a request can use.
type Options struct {
	Catalogue   *Catalogue         `json:"catalogue"`
	GearPresets map[string]Gear    `json:"gearPresets"`
	Stats       []string           `json:"stats"`
	Consumables []ConsumableOption `json:"consumables"`
	Buffs       []BuffOption       `json:"buffs"`
	BossTypes   []string           `json:"bossTypes"`
	Weapons     []string           `json:"weapons"`
	Ranged      []string           `json:"rangedWeapons"`
	Triggers    []string           `json:"effectTriggers"`
	HunterPets  []string           `json:"hunterPets"`
}

type ConsumableOption struct {
	Name  string             `json:"name"`
	Stats map[string]float64 `json:"stats"`
}

// BuffOption is a buff or a debuff which other players can bring.
type BuffOption struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"` // raid, party, player, debuff
	Max    int    `json:"max"`  // 1 for yes or no, 2 when it can be talented, more for a number.
	InRaid any    `json:"inRaid"`
}

func GetOptions() *Options {
	options := &Options{
		Catalogue: GetCatalogue(), GearPresets: gearPresets, BossTypes: sorted(slices.Collect(maps.Keys(mobTypes))),
		Weapons: sorted(slices.Collect(maps.Keys(weaponTypes))), Ranged: sorted(slices.Collect(maps.Keys(rangedTypes))),
		Triggers: []string{"use", "hit", "weaponCrit", "spell", "spellCrit", "heal", "cast"},
		Stats: []string{"strength", "agility", "stamina", "intellect", "spirit", "spellPower", "attackPower", "hitRating", "critRating", "hasteRating",
			"expertiseRating", "armorPenetrationRating", "mp5", "armor", "defenseRating", "dodgeRating", "parryRating", "blockRating", "blockValue"},
	}
	for id, name := range proto.Hunter_Options_PetType_name {
		if id != int32(proto.Hunter_Options_PetNone) {
			options.HunterPets = append(options.HunterPets, name)
		}
	}
	slices.Sort(options.HunterPets)
	for _, name := range sorted(slices.Collect(maps.Keys(consumables))) {
		options.Consumables = append(options.Consumables, ConsumableOption{name, consumables[name]})
	}
	for _, group := range []struct {
		kind    string
		message protoreflect.ProtoMessage
	}{{"raid", &proto.RaidBuffs{}}, {"party", &proto.PartyBuffs{}}, {"player", &proto.IndividualBuffs{}}, {"debuff", &proto.Debuffs{}}} {
		fields := group.message.ProtoReflect().Descriptor().Fields()
		for i := 0; i < fields.Len(); i++ {
			field := fields.Get(i)
			buff := BuffOption{Name: string(field.JSONName()), Kind: group.kind, Max: 1}
			switch field.Kind() {
			case protoreflect.EnumKind:
				buff.Max = 2
			case protoreflect.BoolKind:
			default:
				buff.Max = 1000
			}
			for name, value := range raidPreset {
				if key(name) == key(buff.Name) {
					buff.InRaid = value
				}
			}
			options.Buffs = append(options.Buffs, buff)
		}
	}
	return options
}

// BuildInfo is a build with the choices it leaves open before the fight.
type BuildInfo struct {
	*Build
	Link    string              `json:"link"`
	Choices map[string][]string `json:"choices"`
}

func ReadBuild(request *Request) (*BuildInfo, error) {
	plan, err := NewPlan(request)
	if err != nil {
		return nil, err
	}
	info := &BuildInfo{Build: plan.Build, Link: plan.Build.Link(), Choices: map[string][]string{}}
	plan.Request = &Request{}
	setup := &Setup{Style: "melee"}
	names := map[*string]string{
		&setup.Stance: "stance", &setup.Pet: "pet", &setup.WarlockArmor: "warlockArmor", &setup.MageArmor: "mageArmor", &setup.Seal: "seal", &setup.Aura: "aura",
		&setup.Blessing: "blessing", &setup.Shield: "shield", &setup.ImbueMH: "imbueMH", &setup.ImbueOH: "imbueOH", &setup.EarthTotem: "earthTotem",
		&setup.AirTotem: "airTotem", &setup.FireTotem: "fireTotem", &setup.WaterTotem: "waterTotem",
	}
	for _, field := range plan.fields(setup) {
		info.Choices[names[field.value]] = field.options
	}
	forms := []string{"none"}
	for _, form := range []string{"cat", "bear", "moonkin"} {
		if plan.owns[form+"form"] {
			forms = append(forms, form)
		}
	}
	if plan.owns["shadowform"] {
		forms = append(forms, "shadowform")
	}
	if len(forms) > 1 {
		info.Choices["form"] = forms
	}
	return info, nil
}
