package classless

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
)

// Item effects use made up ids, so that they get their own rows in the results.
const itemEffectIDBase = 900000000

var protoSchools = map[proto.SpellSchool]core.SpellSchool{
	proto.SpellSchool_SpellSchoolPhysical: core.SpellSchoolPhysical,
	proto.SpellSchool_SpellSchoolArcane:   core.SpellSchoolArcane,
	proto.SpellSchool_SpellSchoolFire:     core.SpellSchoolFire,
	proto.SpellSchool_SpellSchoolFrost:    core.SpellSchoolFrost,
	proto.SpellSchool_SpellSchoolHoly:     core.SpellSchoolHoly,
	proto.SpellSchool_SpellSchoolNature:   core.SpellSchoolNature,
	proto.SpellSchool_SpellSchoolShadow:   core.SpellSchoolShadow,
}

func (cl *Classless) registerItemEffects() {
	for i, effect := range cl.Options.ItemEffects {
		cl.registerItemEffect(core.ActionID{SpellID: itemEffectIDBase + int32(i)}, effect)
	}

	if cl.Options.ManaPotion {
		metrics := cl.NewManaMetrics(core.ActionID{ItemID: 13444})
		cl.registerPotion(13444, core.CooldownTypeMana, func(sim *core.Simulation) {
			cl.AddMana(sim, sim.Roll(1350, 2250), metrics)
		}, func(_ *core.Simulation, _ *core.Character) bool {
			return cl.MaxMana()-cl.CurrentMana() >= 2250 || cl.CurrentManaPercent() < 0.2
		})
	}
	if cl.Options.RagePotion {
		metrics := cl.NewRageMetrics(core.ActionID{ItemID: 13442})
		aura := cl.NewTemporaryStatsAura("Mighty Rage Potion", core.ActionID{ItemID: 13442}, stats.Stats{stats.Strength: 60}, 20*time.Second)
		cl.registerPotion(13442, core.CooldownTypeDPS, func(sim *core.Simulation) {
			cl.AddRage(sim, sim.Roll(45, 75), metrics)
			aura.Activate(sim)
		}, nil)
	}
}

// Only one potion may be drunk per fight.
func (cl *Classless) registerPotion(id int32, cooldownType core.CooldownType, effect func(sim *core.Simulation), when core.CooldownActivationCondition) {
	spell := cl.RegisterSpell(core.SpellConfig{
		ActionID:     core.ActionID{ItemID: id},
		Flags:        core.SpellFlagNoOnCastComplete | core.SpellFlagAPL,
		Cast:         core.CastConfig{CD: core.Cooldown{Timer: cl.NewTimer(), Duration: time.Hour}},
		ApplyEffects: func(sim *core.Simulation, _ *core.Unit, _ *core.Spell) { effect(sim) },
	})
	cl.AddMajorCooldown(core.MajorCooldown{Spell: spell, Type: cooldownType, ShouldActivate: when})
}

func (cl *Classless) registerItemEffect(id core.ActionID, effect *proto.Classless_ItemEffect) {
	var aura *core.Aura
	if effect.Duration > 0 && len(effect.Stats) > 0 {
		bonus := stats.FromFloatArray(effect.Stats)
		duration := core.DurationFromSeconds(effect.Duration)
		if effect.MaxStacks > 1 {
			aura = core.MakeStackingAura(cl.Character, core.StackingStatAura{
				Aura:          core.Aura{Label: effect.Name, ActionID: id, Duration: duration, MaxStacks: effect.MaxStacks},
				BonusPerStack: bonus,
			})
		} else {
			aura = cl.NewTemporaryStatsAura(effect.Name, id, bonus, duration)
		}
	}

	var damage *core.Spell
	if effect.DamageMax > 0 {
		school := protoSchools[effect.School]
		config := core.SpellConfig{
			ActionID:         id.WithTag(1),
			SpellSchool:      school,
			ProcMask:         core.ProcMaskEmpty,
			Flags:            core.SpellFlagNoOnCastComplete,
			DamageMultiplier: 1,
			ThreatMultiplier: 1,
		}
		if school == core.SpellSchoolPhysical {
			config.CritMultiplier = cl.DefaultMeleeCritMultiplier()
		} else {
			config.CritMultiplier = cl.DefaultSpellCritMultiplier()
		}
		config.ApplyEffects = func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			outcome := spell.OutcomeMagicHitAndCrit
			if school == core.SpellSchoolPhysical {
				outcome = spell.OutcomeMeleeSpecialHitAndCrit
			}
			spell.CalcAndDealDamage(sim, target, sim.Roll(effect.DamageMin, effect.DamageMax), outcome)
		}
		damage = cl.RegisterSpell(config)
	}

	var metrics *core.ResourceMetrics
	if effect.Mana > 0 {
		metrics = cl.NewManaMetrics(id)
	}

	inExtraAttack := false
	trigger := func(sim *core.Simulation, target *core.Unit) {
		if aura != nil {
			aura.Activate(sim)
			if aura.MaxStacks > 1 {
				aura.AddStack(sim)
			}
		}
		if damage != nil {
			damage.Cast(sim, target)
		}
		if metrics != nil {
			cl.AddMana(sim, effect.Mana, metrics)
		}
		if effect.ExtraAttacks > 0 && !inExtraAttack {
			inExtraAttack = true
			for i := int32(0); i < effect.ExtraAttacks; i++ {
				cl.AutoAttacks.MHAuto().Cast(sim, target)
			}
			inExtraAttack = false
		}
	}

	if effect.Trigger == proto.Classless_ItemEffect_Use {
		cooldown := effect.Cooldown
		if cooldown == 0 {
			cooldown = 120
		}
		cooldownType := core.CooldownTypeDPS
		if effect.Mana > 0 {
			cooldownType = core.CooldownTypeMana
		}
		cl.registerCooldown(core.SpellConfig{
			ActionID:     id,
			Cast:         core.CastConfig{CD: core.Cooldown{Timer: cl.NewTimer(), Duration: core.DurationFromSeconds(cooldown)}},
			ApplyEffects: func(sim *core.Simulation, target *core.Unit, _ *core.Spell) { trigger(sim, target) },
		}, cooldownType)
		return
	}

	config := core.ProcTrigger{
		Name:       effect.Name + " Trigger",
		ActionID:   id,
		Callback:   core.CallbackOnSpellHitDealt,
		Outcome:    core.OutcomeLanded,
		ProcChance: effect.Chance,
		PPM:        effect.Ppm,
		ICD:        core.DurationFromSeconds(effect.Cooldown),
		Handler: func(sim *core.Simulation, _ *core.Spell, result *core.SpellResult) {
			target := cl.CurrentTarget
			if result != nil && result.Target != nil && cl.IsOpponent(result.Target) {
				target = result.Target
			}
			trigger(sim, target)
		},
	}
	if config.PPM > 0 {
		config.ProcChance = 1
	}
	switch effect.Trigger {
	case proto.Classless_ItemEffect_Hit, proto.Classless_ItemEffect_WeaponCrit:
		config.ProcMask = core.ProcMaskMeleeOrRanged
		if effect.Trigger == proto.Classless_ItemEffect_WeaponCrit {
			config.Outcome = core.OutcomeCrit
		}
	case proto.Classless_ItemEffect_Spell, proto.Classless_ItemEffect_SpellCrit:
		config.ProcMask = core.ProcMaskSpellDamage
		if effect.Trigger == proto.Classless_ItemEffect_SpellCrit {
			config.Outcome = core.OutcomeCrit
		}
	case proto.Classless_ItemEffect_Heal:
		config.Callback = core.CallbackOnHealDealt
		config.Outcome = core.OutcomeEmpty
	case proto.Classless_ItemEffect_Cast:
		config.Callback = core.CallbackOnCastComplete
		config.ProcMask = core.ProcMaskSpellDamage | core.ProcMaskSpellHealing
		config.Outcome = core.OutcomeEmpty
	}
	if config.PPM > 0 && config.ProcMask.Matches(core.ProcMaskSpellDamage|core.ProcMaskSpellHealing) {
		// Procs per minute of spells count as a chance per 1.5 seconds.
		config.ProcChance, config.PPM = min(config.PPM/40, 1), 0
	}
	core.MakeProcTriggerAura(&cl.Unit, config)
}
