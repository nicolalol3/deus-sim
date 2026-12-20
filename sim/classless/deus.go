package classless

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
)

const (
	// Base mana is what "% of base mana" costs refer to.
	DefaultBaseMana = 1400.0
	AgilityPerCrit  = 32.47
	AgilityPerDodge = 20.0

	// Client tables for the classless class at level 60.
	BaseMeleeCrit = 7.48
	BaseSpellCrit = 1.85
)

// Rules of Deus which do not belong to a single talent.
func (cl *Classless) applyDeusTalents() {
	cl.AddStats(stats.Stats{
		stats.MeleeCrit: BaseMeleeCrit * core.CritRatingPerCritChance,
		stats.SpellCrit: BaseSpellCrit * core.CritRatingPerCritChance,
	})

	// "Ranged attacks are 15% faster" for hunters.
	if cl.Owns("Auto Shot") {
		switch cl.rangedType() {
		case proto.RangedWeaponType_RangedWeaponTypeBow, proto.RangedWeaponType_RangedWeaponTypeCrossbow, proto.RangedWeaponType_RangedWeaponTypeGun:
			cl.PseudoStats.RangedSpeedMultiplier *= 1.15
		}
	}

	if cl.t("shaman.lava_lash") > 0 {
		aura := cl.RegisterAura(core.Aura{
			Label:     "Lava Lash Fire Bonus",
			ActionID:  core.ActionID{SpellID: 60103, Tag: 1},
			Duration:  12 * time.Second,
			MaxStacks: 4,
			OnGain: func(_ *core.Aura, _ *core.Simulation) {
				cl.PseudoStats.SchoolDamageDealtMultiplier[stats.SchoolIndexFire] *= 1.15
			},
			OnExpire: func(_ *core.Aura, _ *core.Simulation) {
				cl.PseudoStats.SchoolDamageDealtMultiplier[stats.SchoolIndexFire] /= 1.15
			},
		})
		onDamage := func(_ *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
			if spell == cl.shaman.LavaLash {
				if result.Landed() {
					aura.Activate(sim)
					aura.SetStacks(sim, 4)
				}
			} else if aura.IsActive() && result.Damage > 0 && spell.SpellSchool.Matches(core.SpellSchoolFire) {
				aura.RemoveStack(sim)
			}
		}
		core.MakePermanent(cl.RegisterAura(core.Aura{
			Label:                 "Lava Lash Trigger",
			OnSpellHitDealt:       onDamage,
			OnPeriodicDamageDealt: onDamage,
		}))
	}

	if cl.t("warrior.single_minded_fury") > 0 && cl.HasMHWeapon() && cl.HasOHWeapon() &&
		cl.MainHand().HandType != proto.HandType_HandTypeTwoHand && cl.OffHand().HandType != proto.HandType_HandTypeTwoHand {
		cl.PseudoStats.SchoolDamageDealtMultiplier[stats.SchoolIndexPhysical] *= 1.10
	}
}
