package classless

import (
	"fmt"
	"strings"
	"testing"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// Learns every talent and ability at once and casts each of them.
func TestEverything(t *testing.T) {
	var talents []string
	for _, msg := range []protoreflect.ProtoMessage{
		&proto.WarriorTalents{}, &proto.RogueTalents{}, &proto.HunterTalents{}, &proto.PaladinTalents{}, &proto.DruidTalents{},
		&proto.ShamanTalents{}, &proto.PriestTalents{}, &proto.MageTalents{}, &proto.WarlockTalents{},
	} {
		d := msg.ProtoReflect().Descriptor()
		class := strings.ToLower(strings.TrimSuffix(string(d.Name()), "Talents"))
		for i := 0; i < d.Fields().Len(); i++ {
			talents = append(talents, fmt.Sprintf("%s.%s=1", class, d.Fields().Get(i).Name()))
		}
	}
	var abilities []string
	for _, name := range spellNames {
		abilities = append(abilities, name)
	}
	abilities = append(abilities, "Stance Pack", "Bear Form", "Aspect of the Hawk", "Judgement of Light", "Mangle (Cat)", "Mangle (Bear)", "Savage Defense")

	var failed []string
	for _, form := range []proto.Classless_Form{proto.Classless_NoForm, proto.Classless_Cat, proto.Classless_Bear, proto.Classless_Moonkin, proto.Classless_Shadowform} {
		p := testPlayer(abilities, strings.Join(talents, ";"))
		p.GetClassless().Options.Form = form
		if probe := core.RunRaidSim(&proto.RaidSimRequest{
			Raid:       core.SinglePlayerRaidProto(p, &proto.PartyBuffs{}, &proto.RaidBuffs{}, &proto.Debuffs{}),
			Encounter:  core.MakeSingleTargetEncounter(0),
			SimOptions: &proto.SimOptions{Iterations: 1, RandomSeed: 1},
		}); probe.ErrorResult != "" {
			t.Fatal(form, firstLines(probe.ErrorResult, 14))
		}
		raid := core.SinglePlayerRaidProto(p, &proto.PartyBuffs{}, &proto.RaidBuffs{}, &proto.Debuffs{})
		env, _, _ := core.NewEnvironment(raid, core.MakeSingleTargetEncounter(0), false)
		cl := env.Raid.Parties[0].Players[0].(*Classless)

		var list []*proto.APLListItem
		for _, spell := range cl.Spellbook {
			if !spell.Flags.Matches(core.SpellFlagAPL) {
				continue
			}
			list = append(list, &proto.APLListItem{Action: &proto.APLAction{Action: &proto.APLAction_CastSpell{CastSpell: &proto.APLActionCastSpell{SpellId: spell.ActionID.ToProto()}}}})
		}
		if form == proto.Classless_NoForm {
			t.Log(len(cl.Spellbook), "spells,", len(list), "castable,", len(cl.Classless.NotOwned), "blocked")
			for id := range cl.Classless.NotOwned {
				t.Log("blocked", id, spellNames[id.SpellID])
			}
		}
		// One spell per run, so that each of them really gets cast.
		for _, item := range list {
			p.Rotation = &proto.APLRotation{Type: proto.APLRotation_TypeAPL, PriorityList: []*proto.APLListItem{item}}
			res := core.RunRaidSim(&proto.RaidSimRequest{
				Raid:       raid,
				Encounter:  core.MakeSingleTargetEncounter(0),
				SimOptions: &proto.SimOptions{Iterations: 2, RandomSeed: 1},
			})
			id := item.Action.GetCastSpell().SpellId
			if res.ErrorResult != "" && !strings.Contains(res.ErrorResult, "Infinite loop") {
				failed = append(failed, fmt.Sprintf("%v %v %s: %s", form, id, spellNames[id.GetSpellId()], firstLines(res.ErrorResult, 14)))
			}
		}
	}
	for _, f := range failed {
		t.Error(f)
	}
}

func firstLines(s string, n int) string {
	lines := strings.Split(s, "\n")
	return strings.Join(lines[:min(n, len(lines))], "\n")
}
