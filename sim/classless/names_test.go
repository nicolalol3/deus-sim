package classless

import (
	"strings"
	"testing"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// allTalents lists every talent of the simulator with the given points.
func allTalents(points string) string {
	var talents []string
	for _, msg := range []protoreflect.ProtoMessage{
		&proto.WarriorTalents{}, &proto.RogueTalents{}, &proto.HunterTalents{}, &proto.PaladinTalents{}, &proto.DruidTalents{},
		&proto.ShamanTalents{}, &proto.PriestTalents{}, &proto.MageTalents{}, &proto.WarlockTalents{},
	} {
		d := msg.ProtoReflect().Descriptor()
		class := strings.ToLower(strings.TrimSuffix(string(d.Name()), "Talents"))
		for i := 0; i < d.Fields().Len(); i++ {
			talents = append(talents, class+"."+string(d.Fields().Get(i).Name())+"="+points)
		}
	}
	return strings.Join(talents, ";")
}

// Every row of the results needs a readable name.
func TestNames(t *testing.T) {
	var abilities []string
	for _, name := range spellNames {
		abilities = append(abilities, name)
	}
	seen := map[string]bool{}
	check := func(kind string, unit string, id core.ActionID, label string) {
		if name := ActionName(id); (strings.HasPrefix(name, "Spell ") || strings.HasPrefix(name, "Item ")) && !id.IsEmptyAction() && !seen[kind+name+label] {
			seen[kind+name+label] = true
			t.Errorf("%s of %s has no name: %s %q", kind, unit, name, label)
		}
	}
	var racials []string
	for _, racial := range GetCatalogue().Racials {
		racials = append(racials, racial.Name)
	}
	for _, pet := range []proto.Warlock_Options_Summon{0, 1, 2, 3, 4, 5} {
		p := testPlayer(abilities, allTalents("1"))
		p.GetClassless().Options.Racials = racials
		p.GetClassless().Options.Warlock = &proto.Warlock_Options{Summon: pet}
		p.GetClassless().Options.ManaPotion = true
		raid := core.SinglePlayerRaidProto(p, &proto.PartyBuffs{}, &proto.RaidBuffs{}, &proto.Debuffs{})
		env, _, _ := core.NewEnvironment(raid, core.MakeSingleTargetEncounter(0), false)
		for _, unit := range env.AllUnits {
			for _, spell := range unit.Spellbook {
				check("Spell", unit.Label, spell.ActionID, "")
			}
			for _, aura := range unit.GetAuras() {
				check("Aura", unit.Label, aura.ActionID, aura.Label)
			}
		}
	}
}
