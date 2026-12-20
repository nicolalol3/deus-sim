package classless

import (
	"testing"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
)

func init() { RegisterClassless() }

func testSword() *proto.ItemSpec {
	item, err := weaponItem(&Weapon{Type: "sword", Min: 81, Max: 151, Speed: 2.8}, proto.ItemSlot_ItemSlotMainHand)
	if err != nil {
		panic(err)
	}
	return item
}

func testPlayer(abilities []string, talents string) *proto.Player {
	bonus := make([]float64, 60)
	bonus[stats.Health] = 3000
	return &proto.Player{
		Name:          "Test",
		Class:         proto.Class_ClassClassless,
		TalentsString: core.NamedTalentsPrefix + talents,
		Equipment:     &proto.EquipmentSpec{Items: []*proto.ItemSpec{{}, {}, {}, {}, {}, {}, {}, {}, {}, {}, {}, {}, {}, {}, testSword()}},
		Consumes:      &proto.Consumes{},
		Buffs:         &proto.IndividualBuffs{},
		BonusStats:    &proto.UnitStats{Stats: bonus},
		Spec: &proto.Player_Classless{Classless: &proto.Classless{Options: &proto.Classless_Options{
			Abilities: abilities,
		}}},
		Rotation: &proto.APLRotation{Type: proto.APLRotation_TypeAPL},
	}
}

func TestSmoke(t *testing.T) {
	p := testPlayer([]string{"Shadow Bolt", "Corruption", "Heroic Strike"}, "warrior.flurry=5;shaman.flurry=5;mage.arcane_concentration=5;druid.omen_of_clarity=1;shaman.elemental_focus=1")
	req := &proto.RaidSimRequest{
		Raid:       core.SinglePlayerRaidProto(p, &proto.PartyBuffs{}, &proto.RaidBuffs{}, &proto.Debuffs{}),
		Encounter:  core.MakeSingleTargetEncounter(0),
		SimOptions: &proto.SimOptions{Iterations: 20, RandomSeed: 1},
	}
	res := core.RunRaidSim(req)
	if res.ErrorResult != "" {
		t.Fatal(res.ErrorResult)
	}
	t.Log(res.RaidMetrics.Dps.Avg)
}
