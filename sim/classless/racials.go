package classless

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
)

func (cl *Classless) addWeaponSpec(mask core.ProcMask, apply func(spell *core.Spell)) {
	if mask == core.ProcMaskUnknown {
		return
	}
	cl.OnSpellRegistered(func(spell *core.Spell) {
		if spell.ProcMask.Matches(mask) {
			apply(spell)
		}
	})
}

func (cl *Classless) rangedType() proto.RangedWeaponType {
	if ranged := cl.Ranged(); ranged != nil && ranged.ID != 0 {
		return ranged.RangedWeaponType
	}
	return proto.RangedWeaponType_RangedWeaponTypeUnknown
}

// Passive racials change stats, the others are cooldowns.
func (cl *Classless) applyRacials() {
	swords := cl.GetProcMaskForTypes(proto.WeaponType_WeaponTypeSword)
	maces := cl.GetProcMaskForTypes(proto.WeaponType_WeaponTypeMace)
	axes := cl.GetProcMaskForTypes(proto.WeaponType_WeaponTypeAxe, proto.WeaponType_WeaponTypeFist)

	if cl.HasRacial("Sword Specialization") {
		cl.addWeaponSpec(swords, func(spell *core.Spell) {
			spell.BonusExpertiseRating += 5 * core.ExpertisePerQuarterPercentReduction
		})
	}
	if cl.HasRacial("Mace Specialization") {
		cl.addWeaponSpec(maces, func(spell *core.Spell) { spell.BonusArmorPenRating += 5 * core.ArmorPenPerPercentArmor })
	}
	if cl.HasRacial("Axe Specialization") {
		cl.addWeaponSpec(axes, func(spell *core.Spell) { spell.BonusCritRating += 2 * core.CritRatingPerCritChance })
	}

	addCrit := func(percent float64) {
		cl.AddStats(stats.Stats{stats.MeleeCrit: percent * core.CritRatingPerCritChance, stats.SpellCrit: percent * core.CritRatingPerCritChance})
	}
	ranged := cl.rangedType()
	switch ranged {
	case proto.RangedWeaponType_RangedWeaponTypeGun:
		if cl.HasRacial("Gun Specialization") {
			cl.PseudoStats.RangedSpeedMultiplier *= 1.05
		}
	case proto.RangedWeaponType_RangedWeaponTypeThrown:
		if cl.HasRacial("Throwing Specialization") {
			addCrit(2)
		}
	case proto.RangedWeaponType_RangedWeaponTypeBow, proto.RangedWeaponType_RangedWeaponTypeCrossbow:
		if cl.HasRacial("Bow Specialization") {
			cl.addWeaponSpec(core.ProcMaskRanged, func(spell *core.Spell) {
				if spell.CritMultiplier > 1 {
					spell.CritMultiplier *= 1.03
				}
			})
		}
	}
	if cl.HasRacial("Staff Specialization") && cl.MainHand().WeaponType == proto.WeaponType_WeaponTypeStaff {
		cl.PseudoStats.CastSpeedMultiplier *= 1.10
	}
	if cl.HasRacial("Book Specialization") && cl.OffHand().WeaponType == proto.WeaponType_WeaponTypeOffHand {
		cl.OnSpellRegistered(func(spell *core.Spell) {
			if isHealing(spell) {
				spell.DamageMultiplier *= 1.10
			}
		})
	}
	if cl.HasRacial("Shield Specialization") && cl.OffHand().WeaponType == proto.WeaponType_WeaponTypeShield {
		cl.MultiplyStat(stats.Armor, 1.05)
	}

	if cl.HasRacial("Viciousness") {
		addCrit(1)
	}
	if cl.HasRacial("Time is Money") {
		cl.PseudoStats.CastSpeedMultiplier *= 1.01
		cl.PseudoStats.MeleeSpeedMultiplier *= 1.01
		cl.PseudoStats.RangedSpeedMultiplier *= 1.01
	}
	if cl.HasRacial("The Human Spirit") {
		cl.MultiplyStat(stats.Spirit, 1.05)
	}
	if cl.HasRacial("Expansive Mind") {
		cl.MultiplyStat(stats.Intellect, 1.05)
	}
	if cl.HasRacial("Endurance") {
		cl.MultiplyStat(stats.Health, 1.05)
	}
	if cl.HasRacial("Quickness") {
		cl.PseudoStats.BaseDodge += 0.02
	}
	if cl.HasRacial("Command") {
		for _, pet := range cl.Pets {
			pet.PseudoStats.DamageDealtMultiplier *= 1.075
		}
	}
	if cl.HasRacial("Beast Slaying") {
		applied := false
		cl.RegisterResetEffect(func(_ *core.Simulation) {
			if applied {
				return
			}
			applied = true
			for _, target := range cl.Env.Encounter.TargetUnits {
				if target.MobType == proto.MobType_MobTypeBeast {
					cl.AttackTables[target.UnitIndex].DamageDealtMultiplier *= 1.10
				}
			}
		})
	}

	cl.registerRacialCooldowns()
}

func (cl *Classless) registerRacialCooldowns() {
	buff := func(name string, id int32, duration time.Duration, cd time.Duration, onGain func(sim *core.Simulation, sign float64)) {
		if !cl.HasRacial(name) {
			return
		}
		aura := cl.RegisterAura(core.Aura{
			Label:    name,
			ActionID: core.ActionID{SpellID: id},
			Duration: duration,
			OnGain:   func(_ *core.Aura, sim *core.Simulation) { onGain(sim, 1) },
			OnExpire: func(_ *core.Aura, sim *core.Simulation) { onGain(sim, -1) },
		})
		cl.registerCooldown(core.SpellConfig{
			ActionID:     aura.ActionID,
			Cast:         core.CastConfig{CD: core.Cooldown{Timer: cl.NewTimer(), Duration: cd}},
			ApplyEffects: func(sim *core.Simulation, _ *core.Unit, _ *core.Spell) { aura.Activate(sim) },
		}, core.CooldownTypeDPS)
	}

	buff("Blood Fury", 33697, 15*time.Second, 2*time.Minute, func(sim *core.Simulation, sign float64) {
		cl.AddStatsDynamic(sim, stats.Stats{stats.AttackPower: 242 * sign, stats.RangedAttackPower: 242 * sign, stats.SpellPower: 123 * sign})
	})
	buff("Berserking", 26297, 15*time.Second, 90*time.Second, func(sim *core.Simulation, sign float64) {
		speed := 1.2
		if sign < 0 {
			speed = 1 / 1.2
		}
		cl.MultiplyCastSpeed(speed)
		cl.MultiplyAttackSpeed(sim, speed)
	})
	buff("Elune's Light", 200431, 15*time.Second, 2*time.Minute, func(sim *core.Simulation, sign float64) {
		crit := 10 * core.CritRatingPerCritChance * sign
		cl.AddStatsDynamic(sim, stats.Stats{stats.MeleeCrit: crit, stats.SpellCrit: crit})
	})

	if cl.HasRacial("Eureka!") {
		var affected []*core.Spell
		aura := cl.RegisterAura(core.Aura{
			Label:     "Eureka!",
			ActionID:  core.ActionID{SpellID: 200432},
			Duration:  30 * time.Second,
			MaxStacks: 3,
			OnInit: func(_ *core.Aura, _ *core.Simulation) {
				affected = cl.SpellsWhere(func(spell *core.Spell) bool {
					return spell.Flags.Matches(core.SpellFlagAPL) && spell.DamageMultiplier > 0
				})
			},
			OnGain: func(_ *core.Aura, _ *core.Simulation) {
				for _, spell := range affected {
					spell.DamageMultiplier *= 1.1
					spell.CostMultiplier -= 0.1
				}
			},
			OnExpire: func(_ *core.Aura, _ *core.Simulation) {
				for _, spell := range affected {
					spell.DamageMultiplier /= 1.1
					spell.CostMultiplier += 0.1
				}
			},
			OnCastComplete: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell) {
				if spell.Flags.Matches(core.SpellFlagAPL) && spell.DamageMultiplier > 0 {
					aura.RemoveStack(sim)
				}
			},
		})
		cl.registerCooldown(core.SpellConfig{
			ActionID: aura.ActionID,
			Cast:     core.CastConfig{CD: core.Cooldown{Timer: cl.NewTimer(), Duration: 2 * time.Minute}},
			ApplyEffects: func(sim *core.Simulation, _ *core.Unit, _ *core.Spell) {
				aura.Activate(sim)
				aura.SetStacks(sim, 3)
			},
		}, core.CooldownTypeDPS)
	}

	if cl.HasRacial("Arcane Torrent") {
		metrics := cl.NewManaMetrics(core.ActionID{SpellID: 28730})
		cl.registerCooldown(core.SpellConfig{
			ActionID: core.ActionID{SpellID: 28730},
			Cast:     core.CastConfig{CD: core.Cooldown{Timer: cl.NewTimer(), Duration: 2 * time.Minute}},
			ExtraCastCondition: func(_ *core.Simulation, _ *core.Unit) bool {
				return cl.CurrentManaPercent() < 0.9
			},
			ApplyEffects: func(sim *core.Simulation, _ *core.Unit, _ *core.Spell) {
				cl.AddMana(sim, 0.06*cl.MaxMana(), metrics)
			},
		}, core.CooldownTypeMana)
	}

	if cl.HasRacial("Rocket Barrage") {
		cl.registerCooldown(core.SpellConfig{
			ActionID:         core.ActionID{SpellID: 200435},
			SpellSchool:      core.SpellSchoolFire,
			ProcMask:         core.ProcMaskEmpty,
			Cast:             core.CastConfig{CD: core.Cooldown{Timer: cl.NewTimer(), Duration: 2 * time.Minute}},
			DamageMultiplier: 1,
			CritMultiplier:   cl.DefaultSpellCritMultiplier(),
			ThreatMultiplier: 1,
			ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
				damage := 121 + 0.43*spell.SpellPower() + 0.25*spell.MeleeAttackPower()
				spell.CalcAndDealDamage(sim, target, damage, spell.OutcomeMagicHitAndCrit)
			},
		}, core.CooldownTypeDPS)
	}
}

// Buffs which the character keeps up alone. They are treated as always active.
func (cl *Classless) addOwnRaidBuffs(raidBuffs *proto.RaidBuffs) {
	tristate := func(current proto.TristateEffect, owned bool, improved bool) proto.TristateEffect {
		return max(current, core.MakeTristateValue(owned, owned && improved))
	}

	raidBuffs.GiftOfTheWild = tristate(raidBuffs.GiftOfTheWild, cl.Owns("Mark of the Wild") || cl.Owns("Gift of the Wild"), cl.t("druid.improved_mark_of_the_wild") >= 2)
	raidBuffs.Thorns = tristate(raidBuffs.Thorns, cl.Owns("Thorns"), cl.t("druid.brambles") >= 3)
	raidBuffs.PowerWordFortitude = tristate(raidBuffs.PowerWordFortitude, cl.Owns("Power Word: Fortitude") || cl.Owns("Prayer of Fortitude"), cl.t("priest.improved_power_word_fortitude") >= 2)
	raidBuffs.BattleShout = tristate(raidBuffs.BattleShout, cl.Owns("Battle Shout"), cl.t("warrior.commanding_presence") >= 2)
	raidBuffs.DivineSpirit = raidBuffs.DivineSpirit || cl.Owns("Divine Spirit") || cl.Owns("Prayer of Spirit")
	raidBuffs.ArcaneBrilliance = raidBuffs.ArcaneBrilliance || cl.Owns("Arcane Intellect") || cl.Owns("Arcane Brilliance")

	cl.warrior.AddRaidBuffs(raidBuffs)
	cl.hunter.AddRaidBuffs(raidBuffs)
	cl.warlock.AddRaidBuffs(raidBuffs)
	cl.shaman.AddRaidBuffs(raidBuffs)
	cl.paladin.AddRaidBuffs(raidBuffs)
	raidBuffs.ArcaneEmpowerment = raidBuffs.ArcaneEmpowerment || cl.mage.Talents.ArcaneEmpowerment == 3
	marks, thorns := raidBuffs.GiftOfTheWild, raidBuffs.Thorns
	cl.druid.AddRaidBuffs(raidBuffs)
	raidBuffs.GiftOfTheWild, raidBuffs.Thorns = marks, thorns
}

func (cl *Classless) addOwnPartyBuffs(partyBuffs *proto.PartyBuffs) {
	if cl.HasRacial("Heroic Presence") {
		partyBuffs.HeroicPresence = true
	}
	cl.shaman.AddPartyBuffs(partyBuffs)
}
