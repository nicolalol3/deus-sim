package classless

import (
	"slices"
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
)

func init() {
	for id, name := range map[int32]string{
		2050: "Lesser Heal", 64843: "Divine Hymn", 740: "Tranquility", 18562: "Swiftmend", 53563: "Beacon of Light", 208013: "Guardian of Ancient Kings",
		20166: "Seal of Wisdom", 208019: "Dark Intent",
	} {
		if _, ok := spellNames[id]; !ok {
			spellNames[id] = name
		}
	}
}

func (cl *Classless) hasExtra(name string) bool { return slices.Contains(cl.Options.Extras, name) }

// Effects chosen before the fight which only change the character.
func (cl *Classless) applyExtras() {
	if cl.hasExtra("rockbiter") && cl.Owns("Rockbiter Weapon") {
		cl.PseudoStats.ThreatMultiplier *= 1.3
		cl.PseudoStats.DamageTakenMultiplier *= 0.95
	}
	if cl.hasExtra("darkintent") && cl.Owns("Dark Intent") {
		// The damage over time part depends on the critical strikes of the other player, and is left out.
		cl.PseudoStats.CastSpeedMultiplier *= 1.03
		cl.PseudoStats.MeleeSpeedMultiplier *= 1.03
		cl.PseudoStats.RangedSpeedMultiplier *= 1.03
	}
	stone := cl.Options.Warlock.GetWeaponImbue()
	if stone != proto.Warlock_Options_NoWeaponImbue {
		// Warlock spells have this bonus in their own code.
		cl.OnSpellRegistered(func(spell *core.Spell) {
			if spell.OwnerClass != "" && spell.OwnerClass != "warlock" && isMagic(spell) && !isHealing(spell) &&
				spell.HasDots() == (stone == proto.Warlock_Options_GrandSpellstone) {
				spell.DamageMultiplierAdditive += 0.01
			}
		})
	}
	if cl.hasExtra("aspectofthebeast") && cl.Owns("Aspect of the Beast") {
		cl.MultiplyStat(stats.AttackPower, 1.05)
		if pet := cl.hunter.ActivePet(); pet != nil {
			pet.MultiplyStat(stats.AttackPower, 1.05)
		}
	}
}

func (cl *Classless) registerMoreAbilities() {
	cl.registerArchangel()
	cl.registerSealOfWisdom()
	cl.registerSwiftmend()
	cl.registerHealCopies()

	ally := func(target *core.Unit) *core.Unit {
		if target.Type == core.EnemyUnit {
			return &cl.Unit
		}
		return target
	}
	spiritual := 1 + 0.02*cl.t("priest.spiritual_healing")
	gift := 1 + 0.02*cl.t("druid.gift_of_nature")
	cl.registerChannelledHeal("priest", 64843, core.SpellSchoolHoly, 0.63, spiritual, 3, func(sim *core.Simulation, spell *core.Spell, target *core.Unit) float64 {
		return sim.Roll(756, 836) + 0.5362*spell.HealingPower(ally(target))
	})
	cl.registerChannelledHeal("druid", 740, core.SpellSchoolNature, 0.70, gift, 5, func(_ *core.Simulation, spell *core.Spell, target *core.Unit) float64 {
		return 1097 + 0.538*spell.HealingPower(ally(target))
	})
}

// Four ticks in eight seconds on several allies, every eight minutes.
func (cl *Classless) registerChannelledHeal(class string, id int32, school core.SpellSchool, manaCost float64, multiplier float64, targets int,
	heal func(sim *core.Simulation, spell *core.Spell, target *core.Unit) float64) {
	cl.as(class, func() {
		cl.RegisterSpell(core.SpellConfig{
			ActionID:         core.ActionID{SpellID: id},
			SpellSchool:      school,
			ProcMask:         core.ProcMaskSpellHealing,
			Flags:            core.SpellFlagHelpful | core.SpellFlagAPL,
			ManaCost:         core.ManaCostOptions{BaseCost: manaCost},
			Cast:             core.CastConfig{DefaultCast: core.Cast{GCD: 8 * time.Second}, IgnoreHaste: true, CD: core.Cooldown{Timer: cl.NewTimer(), Duration: 8 * time.Minute}},
			DamageMultiplier: multiplier,
			CritMultiplier:   cl.DefaultHealingCritMultiplier(),
			ThreatMultiplier: 1,
			ApplyEffects: func(sim *core.Simulation, _ *core.Unit, spell *core.Spell) {
				allies := cl.Env.Raid.AllPlayerUnits
				core.StartPeriodicAction(sim, core.PeriodicActionOptions{
					Period: 2 * time.Second, NumTicks: 4,
					OnAction: func(sim *core.Simulation) {
						for _, target := range allies[:min(targets, len(allies))] {
							spell.CalcAndDealHealing(sim, target, heal(sim, spell, target), spell.OutcomeHealingCrit)
						}
					},
				})
			},
		})
	})
}

// Consumes the stacks of Evangelism, or those of Dark Evangelism.
func (cl *Classless) registerArchangel() {
	evangelism, dark := cl.GetAura("Evangelism"), cl.GetAura("Dark Evangelism")
	if evangelism == nil || dark == nil || !cl.Owns("Archangel") {
		return
	}
	id := core.ActionID{SpellID: 208038}
	metrics := cl.NewManaMetrics(id)

	light := cl.RegisterAura(core.Aura{
		Label: "Archangel", ActionID: id, Duration: 18 * time.Second, MaxStacks: 5,
		OnStacksChange: func(_ *core.Aura, _ *core.Simulation, oldStacks int32, newStacks int32) {
			cl.PseudoStats.HealingDealtMultiplier *= (1 + 0.03*float64(newStacks)) / (1 + 0.03*float64(oldStacks))
		},
	})
	var affected []*core.Spell
	shadow := cl.RegisterAura(core.Aura{
		Label: "Dark Archangel", ActionID: id.WithTag(1), Duration: 18 * time.Second, MaxStacks: 5,
		OnInit: func(_ *core.Aura, _ *core.Simulation) {
			affected = cl.SpellsWhere(func(spell *core.Spell) bool {
				switch spellKey(spell) {
				case "mindflay", "mindspike", "mindblast", "shadowworddeath":
					return true
				}
				return false
			})
		},
		OnStacksChange: func(_ *core.Aura, _ *core.Simulation, oldStacks int32, newStacks int32) {
			for _, spell := range affected {
				spell.DamageMultiplier *= (1 + 0.04*float64(newStacks)) / (1 + 0.04*float64(oldStacks))
			}
		},
	})

	cl.as("priest", func() {
		timer := cl.NewTimer()
		for _, kind := range []struct {
			id       core.ActionID
			from, to *core.Aura
			mana     float64
			cooldown time.Duration
			flags    core.SpellFlag
		}{
			{id, evangelism, light, 0.01, 30 * time.Second, core.SpellFlagHelpful},
			{id.WithTag(1), dark, shadow, 0.05, 90 * time.Second, 0},
		} {
			spell := cl.RegisterSpell(core.SpellConfig{
				ActionID: kind.id,
				Flags:    core.SpellFlagNoOnCastComplete | core.SpellFlagAPL | kind.flags,
				Cast:     core.CastConfig{CD: core.Cooldown{Timer: timer, Duration: kind.cooldown}},
				ExtraCastCondition: func(_ *core.Simulation, _ *core.Unit) bool {
					return kind.from.GetStacks() == 5
				},
				ApplyEffects: func(sim *core.Simulation, _ *core.Unit, _ *core.Spell) {
					stacks := kind.from.GetStacks()
					cl.AddMana(sim, kind.mana*float64(stacks)*cl.MaxMana(), metrics)
					kind.from.Deactivate(sim)
					kind.to.Activate(sim)
					kind.to.SetStacks(sim, stacks)
				},
			})
			if kind.flags == 0 {
				cl.AddMajorCooldown(core.MajorCooldown{Spell: spell, Type: core.CooldownTypeDPS})
			}
		}
	})
}

// The chance per minute is the one of the original game, the tooltip does not tell it.
func (cl *Classless) registerSealOfWisdom() {
	if !cl.Owns("Seal of Wisdom") {
		return
	}
	id := core.ActionID{SpellID: 20166}
	metrics := cl.NewManaMetrics(id)
	judgement := cl.RegisterSpell(core.SpellConfig{
		ActionID:         id.WithTag(2),
		SpellSchool:      core.SpellSchoolHoly,
		ProcMask:         core.ProcMaskMeleeOrRangedSpecial,
		Flags:            core.SpellFlagMeleeMetrics,
		DamageMultiplier: 1 + 0.03*cl.t("paladin.seals_of_the_pure"),
		CritMultiplier:   cl.DefaultMeleeCritMultiplier(),
		ThreatMultiplier: 1,
		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			spell.CalcAndDealDamage(sim, target, 1+0.16*spell.MeleeAttackPower()+0.25*spell.SpellPower(), spell.OutcomeMeleeSpecialCritOnly)
		},
	})
	ppm := cl.AutoAttacks.NewPPMManager(15, core.ProcMaskMelee)
	aura := cl.RegisterAura(core.Aura{
		Label: "Seal of Wisdom", Tag: "Seal", ActionID: id, Duration: 30 * time.Minute,
		OnSpellHitDealt: func(_ *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
			if !result.Landed() {
				return
			}
			if key := spellKey(spell); key == "judgementofwisdom" || key == "judgementoflight" {
				judgement.Cast(sim, result.Target)
			} else if spell.ProcMask.Matches(core.ProcMaskMelee) && ppm.Proc(sim, spell.ProcMask, "Seal of Wisdom") {
				cl.AddMana(sim, 0.04*cl.MaxMana(), metrics)
			}
		},
	})
	cl.sealOfWisdom = aura
}

// Consumes a Rejuvenation or a Regrowth.
func (cl *Classless) registerSwiftmend() {
	if !cl.Owns("Swiftmend") {
		return
	}
	find := func(id int32) *core.Spell { return cl.GetSpell(core.ActionID{SpellID: id}) }
	rejuvenation, regrowth := find(774), find(8936)
	source := func(target *core.Unit) (hot *core.Dot, ticks float64) {
		if rejuvenation != nil && rejuvenation.Hot(target).IsActive() {
			return rejuvenation.Hot(target), 4
		}
		if regrowth != nil && regrowth.Hot(target).IsActive() {
			return regrowth.Hot(target), 6
		}
		return nil, 0
	}
	ally := func(target *core.Unit) *core.Unit {
		if target == nil || target.Type == core.EnemyUnit {
			return &cl.Unit
		}
		return target
	}
	cl.as("druid", func() {
		cl.RegisterSpell(core.SpellConfig{
			ActionID:         core.ActionID{SpellID: 18562},
			SpellSchool:      core.SpellSchoolNature,
			ProcMask:         core.ProcMaskSpellHealing,
			Flags:            core.SpellFlagHelpful | core.SpellFlagAPL,
			ManaCost:         core.ManaCostOptions{BaseCost: 0.16},
			Cast:             cl.castConfig(0, 0, 15*time.Second),
			DamageMultiplier: 1, // Already in the heal which is consumed.
			CritMultiplier:   cl.DefaultHealingCritMultiplier(),
			ThreatMultiplier: 1,
			ExtraCastCondition: func(_ *core.Simulation, target *core.Unit) bool {
				hot, _ := source(ally(target))
				return hot != nil
			},
			ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
				target = ally(target)
				hot, ticks := source(target)
				spell.CalcAndDealHealing(sim, target, hot.SnapshotBaseDamage*hot.SnapshotAttackerMultiplier*ticks, spell.OutcomeHealingCrit)
				hot.Cancel(sim)
			},
		})
	})
}

// Beacon of Light and Guardian of Ancient Kings repeat the heals of the caster.
func (cl *Classless) registerHealCopies() {
	copyOf := func(id core.ActionID) *core.Spell {
		return cl.RegisterSpell(core.SpellConfig{
			ActionID: id, SpellSchool: core.SpellSchoolHoly, ProcMask: core.ProcMaskEmpty,
			Flags:            core.SpellFlagHelpful | core.SpellFlagNoOnCastComplete | core.SpellFlagIgnoreModifiers,
			DamageMultiplier: 1, ThreatMultiplier: 1,
		})
	}
	if cl.Owns("Beacon of Light") {
		cl.as("paladin", func() {
			id := core.ActionID{SpellID: 53563}
			copied := copyOf(id.WithTag(1))
			beacon := &cl.Unit
			repeat := func(_ *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
				// The beacon itself is another ally: the healer keeps it on the tank and heals the rest.
				if spell != copied && result.Damage > 0 {
					copied.CalcAndDealHealing(sim, beacon, result.Damage, copied.OutcomeHealing)
				}
			}
			aura := cl.RegisterAura(core.Aura{
				Label: "Beacon of Light", ActionID: id, Duration: time.Minute, OnHealDealt: repeat, OnPeriodicHealDealt: repeat,
			})
			cl.RegisterSpell(core.SpellConfig{
				ActionID: id,
				Flags:    core.SpellFlagHelpful | core.SpellFlagAPL,
				ManaCost: core.ManaCostOptions{BaseCost: 0.35},
				Cast:     cl.castConfig(0, 0, 0),
				ApplyEffects: func(sim *core.Simulation, _ *core.Unit, _ *core.Spell) {
					aura.Activate(sim)
				},
			})
		})
	}
	if cl.Owns("Guardian of Ancient Kings") {
		cl.as("paladin", func() {
			id := core.ActionID{SpellID: 208013}
			copied := copyOf(id.WithTag(1))
			aura := cl.RegisterAura(core.Aura{
				Label: "Guardian of Ancient Kings", ActionID: id, Duration: 30 * time.Second, MaxStacks: 5,
				OnHealDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
					if spell.OwnerClass == "" || spell == copied || !spell.Flags.Matches(core.SpellFlagAPL) || result.Damage <= 0 {
						return
					}
					copied.CalcAndDealHealing(sim, result.Target, result.Damage, copied.OutcomeHealing)
					aura.RemoveStack(sim)
				},
			})
			cl.registerCooldown(core.SpellConfig{
				ActionID: id,
				Flags:    core.SpellFlagHelpful | core.SpellFlagNoOnCastComplete | core.SpellFlagAPL,
				Cast:     core.CastConfig{CD: core.Cooldown{Timer: cl.NewTimer(), Duration: 5 * time.Minute}},
				ApplyEffects: func(sim *core.Simulation, _ *core.Unit, _ *core.Spell) {
					aura.Activate(sim)
					aura.SetStacks(sim, 5)
				},
			}, core.CooldownTypeDPS)
		})
	}
}
