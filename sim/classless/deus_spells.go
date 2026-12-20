package classless

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/stats"
	"github.com/wowsims/wotlk/sim/druid"
)

// Abilities which the original simulator does not have, with the numbers of
// the level 60 tooltips on deuswow.com.

func init() {
	for id, name := range map[int32]string{
		200332: "Colossus Smash", 208010: "Flame Orb", 208023: "Mind Spike", 11129: "Combustion", 208002: "Wild Mushroom",
		208027: "Hand of Gul'dan", 1949: "Hellfire", 5740: "Rain of Fire", 47897: "Shadowflame", 30283: "Shadowfury",
		208035: "Soul Swap", 1495: "Mongoose Bite", 13795: "Immolation Trap", 19306: "Counterattack", 120: "Cone of Cold",
		122: "Frost Nova", HolyShock: "Holy Shock", 15237: "Holy Nova", 14251: "Riposte", 1082: "Claw", 22570: "Maim",
		200360: "Heroic Leap", 689: "Drain Life", 6789: "Death Coil", 5185: "Healing Touch", 774: "Rejuvenation",
		8936: "Regrowth", 33763: "Lifebloom", 635: "Holy Light", 19750: "Flash of Light", 2054: "Heal", 48438: "Wild Growth",
		1776: "Gouge", 19386: "Wyvern Sting", 19503: "Scatter Shot", 208038: "Archangel",
	} {
		if _, ok := spellNames[id]; !ok {
			spellNames[id] = name
		}
	}
}

const HolyShock = 48825

type magicSpell struct {
	class    string
	id       int32
	school   core.SpellSchool
	manaCost float64
	castTime time.Duration
	gcd      time.Duration
	cooldown time.Duration
	min, max float64
	coeff    float64
	aoe      bool
	flags    core.SpellFlag
	onHit    func(sim *core.Simulation, target *core.Unit, spell *core.Spell, result *core.SpellResult)

	dot core.DotConfig
}

func (cl *Classless) castConfig(castTime time.Duration, gcd time.Duration, cooldown time.Duration) core.CastConfig {
	if gcd == 0 {
		gcd = core.GCDDefault
	}
	config := core.CastConfig{DefaultCast: core.Cast{GCD: gcd, CastTime: castTime}}
	if cooldown > 0 {
		config.CD = core.Cooldown{Timer: cl.NewTimer(), Duration: cooldown}
	}
	return config
}

// Registers a direct damage spell which hits one target or every target.
func (cl *Classless) registerMagic(config magicSpell) *core.Spell {
	var spell *core.Spell
	cl.as(config.class, func() {
		spell = cl.RegisterSpell(core.SpellConfig{
			ActionID:         core.ActionID{SpellID: config.id},
			SpellSchool:      config.school,
			ProcMask:         core.ProcMaskSpellDamage,
			Flags:            core.SpellFlagAPL | config.flags,
			ManaCost:         core.ManaCostOptions{BaseCost: config.manaCost},
			Cast:             cl.castConfig(config.castTime, config.gcd, config.cooldown),
			DamageMultiplier: 1,
			CritMultiplier:   cl.DefaultSpellCritMultiplier(),
			ThreatMultiplier: 1,
			Dot:              config.dot,
			ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
				hit := func(target *core.Unit, multiplier float64) {
					damage := (sim.Roll(config.min, config.max) + config.coeff*spell.SpellPower()) * multiplier
					result := spell.CalcDamage(sim, target, damage, spell.OutcomeMagicHitAndCrit)
					if config.onHit != nil {
						config.onHit(sim, target, spell, result)
					}
					spell.DealDamage(sim, result)
				}
				if !config.aoe {
					hit(target, 1)
					return
				}
				for _, aoeTarget := range sim.Encounter.TargetUnits {
					hit(aoeTarget, sim.Encounter.AOECapMultiplier())
				}
			},
		})
	})
	return spell
}

// Registers a spell which damages every target at each tick.
func (cl *Classless) registerAreaDot(class string, name string, id int32, school core.SpellSchool, manaCost float64, cooldown time.Duration,
	flags core.SpellFlag, ticks int32, tickLength time.Duration, haste bool, aoe bool, canCrit bool, tickDamage func(sim *core.Simulation, spell *core.Spell) float64) {
	cl.as(class, func() {
		cl.RegisterSpell(core.SpellConfig{
			ActionID:         core.ActionID{SpellID: id},
			SpellSchool:      school,
			ProcMask:         core.ProcMaskSpellDamage,
			Flags:            core.SpellFlagAPL | flags,
			ManaCost:         core.ManaCostOptions{BaseCost: manaCost},
			Cast:             cl.castConfig(0, 0, cooldown),
			DamageMultiplier: 1,
			CritMultiplier:   cl.DefaultSpellCritMultiplier(),
			ThreatMultiplier: 1,
			Dot: core.DotConfig{
				IsAOE:               true,
				Aura:                core.Aura{Label: name},
				NumberOfTicks:       ticks,
				TickLength:          tickLength,
				AffectedByCastSpeed: haste,
				OnTick: func(sim *core.Simulation, target *core.Unit, dot *core.Dot) {
					damage := tickDamage(sim, dot.Spell)
					outcome := dot.Spell.OutcomeMagicHit
					if canCrit {
						outcome = dot.Spell.OutcomeMagicHitAndCrit
					}
					if !aoe {
						dot.Spell.CalcAndDealPeriodicDamage(sim, cl.CurrentTarget, damage, outcome)
						return
					}
					for _, aoeTarget := range sim.Encounter.TargetUnits {
						dot.Spell.CalcAndDealPeriodicDamage(sim, aoeTarget, damage*sim.Encounter.AOECapMultiplier(), outcome)
					}
				},
			},
			ApplyEffects: func(sim *core.Simulation, _ *core.Unit, spell *core.Spell) {
				spell.AOEDot().Apply(sim)
			},
		})
	})
}

type meleeSpell struct {
	class     string
	id        int32
	energy    float64
	rage      float64
	manaCost  float64
	gcd       time.Duration
	cooldown  time.Duration
	condition func(sim *core.Simulation) bool
	damage    func(sim *core.Simulation, target *core.Unit, spell *core.Spell) float64
	noAvoid   bool
	aoe       bool
	comboPts  int32
	finisher  bool
	onHit     func(sim *core.Simulation, target *core.Unit)
}

func (cl *Classless) registerMelee(config meleeSpell) {
	cl.as(config.class, func() {
		cl.RegisterSpell(core.SpellConfig{
			ActionID:    core.ActionID{SpellID: config.id},
			SpellSchool: core.SpellSchoolPhysical,
			ProcMask:    core.ProcMaskMeleeMHSpecial,
			Flags:       core.SpellFlagMeleeMetrics | core.SpellFlagIncludeTargetBonusDamage | core.SpellFlagAPL,
			EnergyCost:  core.EnergyCostOptions{Cost: config.energy, Refund: 0.8},
			RageCost:    core.RageCostOptions{Cost: config.rage, Refund: 0.8},
			ManaCost:    core.ManaCostOptions{BaseCost: config.manaCost},
			Cast: func() core.CastConfig {
				cast := cl.castConfig(0, config.gcd, config.cooldown)
				cast.IgnoreHaste = true
				if config.gcd < 0 {
					cast.DefaultCast.GCD = 0
				}
				return cast
			}(),
			ExtraCastCondition: func(sim *core.Simulation, _ *core.Unit) bool {
				return (config.condition == nil || config.condition(sim)) && (!config.finisher || cl.ComboPoints() > 0)
			},
			DamageMultiplier: 1,
			CritMultiplier:   cl.DefaultMeleeCritMultiplier(),
			ThreatMultiplier: 1,
			ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
				hit := func(target *core.Unit) *core.SpellResult {
					damage := config.damage(sim, target, spell)
					if config.noAvoid {
						return spell.CalcAndDealDamage(sim, target, damage, spell.OutcomeMeleeSpecialNoBlockDodgeParry)
					}
					return spell.CalcAndDealDamage(sim, target, damage, spell.OutcomeMeleeSpecialHitAndCrit)
				}
				if config.aoe {
					for _, aoeTarget := range sim.Encounter.TargetUnits {
						hit(aoeTarget)
					}
					return
				}
				result := hit(target)
				if !result.Landed() {
					if config.energy > 0 || config.rage > 0 {
						spell.IssueRefund(sim)
					}
					return
				}
				if config.comboPts > 0 {
					cl.AddComboPoints(sim, config.comboPts, spell.ComboPointMetrics())
				}
				if config.finisher {
					points := cl.ComboPoints()
					cl.SpendComboPoints(sim, spell.ComboPointMetrics())
					cl.druid.OnFinisher(sim, points)
				}
				if config.onHit != nil {
					config.onHit(sim, target)
				}
			},
		})
	})
}

func (cl *Classless) registerDeusAbilities() {
	cl.registerDeusWarrior()
	cl.registerDeusMage()
	cl.registerDeusPriest()
	cl.registerDeusWarlock()
	cl.registerDeusHunter()
	cl.registerDeusDruid()
	cl.registerDeusPaladin()
	cl.registerDeusRogue()
	cl.registerDeusHeals()
	cl.registerMoreAbilities()
}

func (cl *Classless) registerDeusWarrior() {
	weaken := cl.RegisterAura(core.Aura{
		Label:    "Colossus Smash",
		ActionID: core.ActionID{SpellID: 200332},
		Duration: 6 * time.Second,
		OnGain: func(_ *core.Aura, sim *core.Simulation) {
			cl.AddStatDynamic(sim, stats.ArmorPenetration, 40*core.ArmorPenPerPercentArmor)
		},
		OnExpire: func(_ *core.Aura, sim *core.Simulation) {
			cl.AddStatDynamic(sim, stats.ArmorPenetration, -40*core.ArmorPenPerPercentArmor)
		},
	})
	cl.registerMelee(meleeSpell{
		class: "warrior", id: 200332, rage: 20, cooldown: 30 * time.Second,
		damage: func(sim *core.Simulation, _ *core.Unit, spell *core.Spell) float64 {
			return 1.2*spell.Unit.MHWeaponDamage(sim, spell.MeleeAttackPower()) + 120 + spell.BonusWeaponDamage()
		},
		onHit: func(sim *core.Simulation, _ *core.Unit) { weaken.Activate(sim) },
	})
	cl.registerMelee(meleeSpell{
		class: "warrior", id: 200360, cooldown: time.Minute, gcd: -1, aoe: true, noAvoid: true,
		damage: func(_ *core.Simulation, _ *core.Unit, spell *core.Spell) float64 {
			return 1 + 0.5*spell.MeleeAttackPower()
		},
	})
}

func (cl *Classless) registerDeusMage() {
	cl.registerAreaDot("mage", "Flame Orb", 208010, core.SpellSchoolFire, 0.06, time.Minute, 0, 15, time.Second, false, false, true,
		func(sim *core.Simulation, _ *core.Spell) float64 { return sim.Roll(87, 112) })
	cl.registerMagic(magicSpell{class: "mage", id: 120, school: core.SpellSchoolFrost, manaCost: 0.25, cooldown: 10 * time.Second, min: 338, max: 368, coeff: 0.2036, aoe: true})
	cl.registerMagic(magicSpell{class: "mage", id: 122, school: core.SpellSchoolFrost, manaCost: 0.07, cooldown: 25 * time.Second, min: 72, max: 82, coeff: 0.043, aoe: true})

	if cl.t("mage.combustion") == 0 {
		return
	}
	var perSecond float64
	var fireDots []*core.Spell
	var combustion *core.Spell
	cl.Env.RegisterPostFinalizeEffect(func() {
		fireDots = cl.SpellsWhere(func(spell *core.Spell) bool {
			return spell != combustion && spell.SpellSchool.Matches(core.SpellSchoolFire) && spell.OwnerClass != "" && spell.HasDots()
		})
	})
	damagePerSecond := func(target *core.Unit) float64 {
		total := 0.0
		for _, spell := range fireDots {
			if dot := spell.Dot(target); dot != nil && dot.IsActive() {
				total += dot.SnapshotBaseDamage * dot.SnapshotAttackerMultiplier / dot.TickPeriod().Seconds()
			}
		}
		return total
	}
	cl.as("mage", func() {
		combustion = cl.RegisterSpell(core.SpellConfig{
			ActionID:         core.ActionID{SpellID: 11129},
			SpellSchool:      core.SpellSchoolFire,
			ProcMask:         core.ProcMaskSpellDamage,
			Flags:            core.SpellFlagAPL | core.SpellFlagNoOnCastComplete,
			Cast:             core.CastConfig{CD: core.Cooldown{Timer: cl.NewTimer(), Duration: 2 * time.Minute}},
			DamageMultiplier: 1,
			CritMultiplier:   cl.DefaultSpellCritMultiplier(),
			ThreatMultiplier: 1,
			ExtraCastCondition: func(_ *core.Simulation, target *core.Unit) bool {
				return target != nil && damagePerSecond(target) > 0
			},
			Dot: core.DotConfig{
				Aura:          core.Aura{Label: "Combustion"},
				NumberOfTicks: 10,
				TickLength:    time.Second,
				OnSnapshot: func(_ *core.Simulation, target *core.Unit, dot *core.Dot, _ bool) {
					dot.SnapshotBaseDamage = perSecond
					dot.SnapshotCritChance = dot.Spell.SpellCritChance(target)
					dot.SnapshotAttackerMultiplier = 1
				},
				OnTick: func(sim *core.Simulation, target *core.Unit, dot *core.Dot) {
					dot.CalcAndDealPeriodicSnapshotDamage(sim, target, dot.OutcomeSnapshotCrit)
				},
			},
			ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
				perSecond = damagePerSecond(target)
				result := spell.CalcAndDealDamage(sim, target, sim.Roll(326, 386)+0.2256*spell.SpellPower(), spell.OutcomeMagicHitAndCrit)
				if result.Landed() {
					spell.Dot(target).Apply(sim)
				}
			},
		})
	})
}

func (cl *Classless) registerDeusPriest() {
	mindMelt := cl.RegisterAura(core.Aura{
		Label:     "Mind Spike",
		ActionID:  core.ActionID{SpellID: 208023},
		Duration:  12 * time.Second,
		MaxStacks: 3,
		OnStacksChange: func(_ *core.Aura, _ *core.Simulation, oldStacks int32, newStacks int32) {
			cl.priest.MindBlast.BonusCritRating += 30 * float64(newStacks-oldStacks) * core.CritRatingPerCritChance
		},
		OnSpellHitDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, _ *core.SpellResult) {
			if spell == cl.priest.MindBlast {
				aura.Deactivate(sim)
			}
		},
	})
	cl.registerMagic(magicSpell{
		class: "priest", id: 208023, school: core.SpellSchoolShadow | core.SpellSchoolFrost, manaCost: 0.12, castTime: 1500 * time.Millisecond, min: 373, max: 417, coeff: 0.492,
		onHit: func(sim *core.Simulation, target *core.Unit, _ *core.Spell, result *core.SpellResult) {
			if !result.Landed() {
				return
			}
			for _, spell := range cl.Spellbook {
				if spell.OwnerClass != "" && spell.HasDots() && spell.SpellSchool.Matches(core.SpellSchoolShadow) {
					if dot := spell.Dot(target); dot != nil && dot.IsActive() {
						dot.Cancel(sim)
					}
				}
			}
			mindMelt.Activate(sim)
			mindMelt.AddStack(sim)
		},
	})
	cl.registerMagic(magicSpell{class: "priest", id: 15237, school: core.SpellSchoolHoly, manaCost: 0.20, min: 181, max: 209, coeff: 0.161, aoe: true})
}

func (cl *Classless) registerDeusWarlock() {
	for _, pet := range []*core.Character{cl.hunter.DemonPet} {
		if pet == nil || !cl.Owns("Hand of Gul'dan") {
			continue
		}
		aura := pet.RegisterAura(core.Aura{
			Label:    "Curse of Gul'dan",
			ActionID: core.ActionID{SpellID: 208027, Tag: 1},
			Duration: 15 * time.Second,
			OnGain: func(aura *core.Aura, _ *core.Simulation) {
				for _, spell := range aura.Unit.Spellbook {
					spell.BonusCritRating += 10 * core.CritRatingPerCritChance
				}
			},
			OnExpire: func(aura *core.Aura, _ *core.Simulation) {
				for _, spell := range aura.Unit.Spellbook {
					spell.BonusCritRating -= 10 * core.CritRatingPerCritChance
				}
			},
		})
		cl.guldanAura = aura
	}
	cl.registerMagic(magicSpell{
		class: "warlock", id: 208027, school: core.SpellSchoolShadow | core.SpellSchoolFire, manaCost: 0.07, castTime: 2 * time.Second, cooldown: 12 * time.Second, min: 780, max: 920, coeff: 0.70,
		onHit: func(sim *core.Simulation, _ *core.Unit, _ *core.Spell, result *core.SpellResult) {
			if cl.guldanAura != nil && result.Landed() {
				cl.guldanAura.Activate(sim)
			}
		},
	})

	cl.registerAreaDot("warlock", "Hellfire", 1949, core.SpellSchoolFire, 0.64, 0, core.SpellFlagChanneled, 15, time.Second, true, true, false,
		func(_ *core.Simulation, spell *core.Spell) float64 { return 212 + 0.143*spell.SpellPower() })
	cl.registerAreaDot("warlock", "Rain of Fire", 5740, core.SpellSchoolFire, 0.57, 0, core.SpellFlagChanneled, 4, 2*time.Second, true, true, true,
		func(_ *core.Simulation, spell *core.Spell) float64 { return 1288.0/4 + 0.286*spell.SpellPower() })

	shadowflameDot := func(sim *core.Simulation, target *core.Unit, spell *core.Spell, result *core.SpellResult) {
		if result.Landed() {
			spell.Dot(target).Apply(sim)
		}
	}
	cl.registerMagic(magicSpell{
		class: "warlock", id: 47897, school: core.SpellSchoolShadow | core.SpellSchoolFire, manaCost: 0.25, cooldown: 15 * time.Second, min: 260, max: 284, coeff: 0.1064, aoe: true, onHit: shadowflameDot,
		dot: core.DotConfig{
			Aura:          core.Aura{Label: "Shadowflame"},
			NumberOfTicks: 4,
			TickLength:    2 * time.Second,
			OnSnapshot: func(_ *core.Simulation, target *core.Unit, dot *core.Dot, _ bool) {
				dot.SnapshotBaseDamage = 272.0 / 4
				dot.SnapshotAttackerMultiplier = dot.Spell.AttackerDamageMultiplier(cl.AttackTables[target.UnitIndex])
			},
			OnTick: func(sim *core.Simulation, target *core.Unit, dot *core.Dot) {
				dot.CalcAndDealPeriodicSnapshotDamage(sim, target, dot.OutcomeTick)
			},
		},
	})
	cl.registerMagic(magicSpell{class: "warlock", id: 30283, school: core.SpellSchoolShadow, manaCost: 0.27, gcd: 500 * time.Millisecond, cooldown: 20 * time.Second, min: 344, max: 410, coeff: 0.1447, aoe: true})
	cl.registerMagic(magicSpell{class: "warlock", id: 6789, school: core.SpellSchoolShadow, manaCost: 0.23, cooldown: 2 * time.Minute, min: 406, max: 406, coeff: 0.214})

	cl.as("warlock", func() {
		cl.RegisterSpell(core.SpellConfig{
			ActionID:         core.ActionID{SpellID: 689},
			SpellSchool:      core.SpellSchoolShadow,
			ProcMask:         core.ProcMaskSpellDamage,
			Flags:            core.SpellFlagAPL | core.SpellFlagChanneled,
			ManaCost:         core.ManaCostOptions{BaseCost: 0.17},
			Cast:             cl.castConfig(0, time.Second, 0),
			DamageMultiplier: 1,
			CritMultiplier:   cl.DefaultSpellCritMultiplier(),
			ThreatMultiplier: 1,
			Dot: core.DotConfig{
				Aura:                core.Aura{Label: "Drain Life"},
				NumberOfTicks:       5,
				TickLength:          time.Second,
				AffectedByCastSpeed: true,
				OnSnapshot: func(_ *core.Simulation, target *core.Unit, dot *core.Dot, _ bool) {
					dot.SnapshotBaseDamage = 71 + 0.143*dot.Spell.SpellPower()
					dot.SnapshotAttackerMultiplier = dot.Spell.AttackerDamageMultiplier(cl.AttackTables[target.UnitIndex])
				},
				OnTick: func(sim *core.Simulation, target *core.Unit, dot *core.Dot) {
					dot.CalcAndDealPeriodicSnapshotDamage(sim, target, dot.OutcomeTick)
				},
			},
			ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
				result := spell.CalcOutcome(sim, target, spell.OutcomeMagicHit)
				if result.Landed() {
					spell.Dot(target).Apply(sim)
				}
				spell.DealOutcome(sim, result)
			},
		})
	})
}

func (cl *Classless) registerDeusHunter() {
	cl.registerMelee(meleeSpell{
		class: "hunter", id: 1495, manaCost: 0.03, cooldown: 5 * time.Second,
		damage: func(_ *core.Simulation, _ *core.Unit, spell *core.Spell) float64 {
			return 115 + 0.2*spell.MeleeAttackPower()
		},
	})

	parried := cl.parryWindow("Counterattack Window", 5*time.Second, cl.t("hunter.counterattack") > 0)
	cl.registerMelee(meleeSpell{
		class: "hunter", id: 19306, manaCost: 0.03, cooldown: 5 * time.Second, noAvoid: true,
		condition: func(_ *core.Simulation) bool { return parried != nil && parried.IsActive() },
		damage: func(_ *core.Simulation, _ *core.Unit, spell *core.Spell) float64 {
			return 132 + 0.2*spell.MeleeAttackPower()
		},
		onHit: func(sim *core.Simulation, _ *core.Unit) { parried.Deactivate(sim) },
	})

	tnt := 1 + 0.02*cl.t("hunter.t_n_t")
	cl.registerAreaDot("hunter", "Immolation Trap", 13795, core.SpellSchoolFire, 0.09, 30*time.Second, 0, 5, 3*time.Second, false, false, false,
		func(_ *core.Simulation, spell *core.Spell) float64 {
			return (138 + 0.02*spell.RangedAttackPower(cl.CurrentTarget)) * tnt
		})
}

// An aura which is active for some seconds after the character parries.
func (cl *Classless) parryWindow(label string, duration time.Duration, needed bool) *core.Aura {
	if !needed {
		return nil
	}
	window := cl.RegisterAura(core.Aura{Label: label, Duration: duration})
	core.MakePermanent(cl.RegisterAura(core.Aura{
		Label: label + " Trigger",
		OnSpellHitTaken: func(_ *core.Aura, sim *core.Simulation, _ *core.Spell, result *core.SpellResult) {
			if result.Outcome.Matches(core.OutcomeParry) {
				window.Activate(sim)
			}
		},
	}))
	return window
}

func (cl *Classless) registerDeusDruid() {
	// Three mushrooms are planted and then detonated together.
	mushrooms := cl.RegisterAura(core.Aura{Label: "Wild Mushroom", ActionID: core.ActionID{SpellID: 208002}, Duration: core.NeverExpires, MaxStacks: 3})
	var detonate *core.Spell
	cl.as("druid", func() {
		detonate = cl.RegisterSpell(core.SpellConfig{
			ActionID:         core.ActionID{SpellID: 208002, Tag: 1},
			SpellSchool:      core.SpellSchoolNature,
			ProcMask:         core.ProcMaskSpellDamage,
			Flags:            core.SpellFlagNoOnCastComplete,
			DamageMultiplier: 1,
			CritMultiplier:   cl.DefaultSpellCritMultiplier(),
			ThreatMultiplier: 1,
			ApplyEffects: func(sim *core.Simulation, _ *core.Unit, spell *core.Spell) {
				for i := int32(0); i < mushrooms.MaxStacks; i++ {
					for _, target := range sim.Encounter.TargetUnits {
						spell.CalcAndDealDamage(sim, target, sim.Roll(256, 310)*sim.Encounter.AOECapMultiplier(), spell.OutcomeMagicHitAndCrit)
					}
				}
			},
		})
		cl.RegisterSpell(core.SpellConfig{
			ActionID:         core.ActionID{SpellID: 208002},
			SpellSchool:      core.SpellSchoolNature,
			ProcMask:         core.ProcMaskEmpty,
			Flags:            core.SpellFlagAPL,
			ManaCost:         core.ManaCostOptions{BaseCost: 0.11},
			Cast:             cl.castConfig(0, time.Second, 0),
			DamageMultiplier: 1,
			ThreatMultiplier: 1,
			ApplyEffects: func(sim *core.Simulation, target *core.Unit, _ *core.Spell) {
				mushrooms.Activate(sim)
				mushrooms.AddStack(sim)
				if mushrooms.GetStacks() == 3 {
					detonate.Cast(sim, target)
					mushrooms.Deactivate(sim)
				}
			},
		})
	})

	cat := func(_ *core.Simulation) bool { return cl.druid.InForm(druid.Cat) }
	savageFury := 1 + 0.1*cl.t("druid.savage_fury")
	cl.registerMelee(meleeSpell{
		class: "druid", id: 1082, energy: 45, gcd: time.Second, condition: cat, comboPts: 1,
		damage: func(sim *core.Simulation, _ *core.Unit, spell *core.Spell) float64 {
			return (115 + spell.Unit.MHWeaponDamage(sim, spell.MeleeAttackPower()) + spell.BonusWeaponDamage()) * savageFury
		},
	})
	cl.registerMelee(meleeSpell{
		class: "druid", id: 22570, energy: 35, gcd: time.Second, cooldown: 10 * time.Second, condition: cat, finisher: true,
		damage: func(sim *core.Simulation, _ *core.Unit, spell *core.Spell) float64 {
			return 45 + 84*float64(cl.ComboPoints()) + spell.Unit.MHWeaponDamage(sim, spell.MeleeAttackPower())
		},
	})
}

func (cl *Classless) registerDeusPaladin() {
	cl.registerMagic(magicSpell{class: "paladin", id: HolyShock, school: core.SpellSchoolHoly, manaCost: 0.18, cooldown: 6 * time.Second, min: 478, max: 517, coeff: 0.3643})
}

func (cl *Classless) registerDeusRogue() {
	parried := cl.parryWindow("Riposte Window", 5*time.Second, cl.t("rogue.riposte") > 0)
	cl.registerMelee(meleeSpell{
		class: "rogue", id: 14251, energy: 10, gcd: time.Second, cooldown: 6 * time.Second, comboPts: 1,
		condition: func(_ *core.Simulation) bool { return parried != nil && parried.IsActive() },
		damage: func(sim *core.Simulation, _ *core.Unit, spell *core.Spell) float64 {
			return 1.5 * (spell.Unit.MHNormalizedWeaponDamage(sim, spell.MeleeAttackPower()) + spell.BonusWeaponDamage())
		},
		onHit: func(sim *core.Simulation, _ *core.Unit) { parried.Deactivate(sim) },
	})
}

type healSpell struct {
	class    string
	id       int32
	school   core.SpellSchool
	manaCost float64
	castTime time.Duration
	cooldown time.Duration
	min, max float64
	coeff    float64
	mult     float64

	ticks      int32
	tickLength time.Duration
	tickHeal   float64
	tickCoeff  float64
}

// Healing spells which the original simulator does not cast. Beacon of Light,
// Swiftmend and Lifebloom's final heal are not simulated.
func (cl *Classless) registerDeusHeals() {
	gift := 1 + 0.02*cl.t("druid.gift_of_nature")
	light := 1 + 0.04*cl.t("paladin.healing_light")
	nature, holy := core.SpellSchoolNature, core.SpellSchoolHoly
	for _, heal := range []healSpell{
		{class: "druid", id: 5185, school: nature, manaCost: 0.33, castTime: 3*time.Second - 100*time.Millisecond*time.Duration(cl.t("druid.naturalist")), min: 1361, max: 1606, coeff: 1.61, mult: gift},
		{class: "druid", id: 774, school: nature, manaCost: 0.18, ticks: 5, tickLength: 3 * time.Second, tickHeal: 222, tickCoeff: 0.31, mult: gift},
		{class: "druid", id: 8936, school: nature, manaCost: 0.29, castTime: 2 * time.Second, min: 802, max: 895, coeff: 0.30, ticks: 7, tickLength: 3 * time.Second, tickHeal: 122, tickCoeff: 0.1878, mult: gift},
		{class: "druid", id: 33763, school: nature, manaCost: 0.28, ticks: 7, tickLength: time.Second, tickHeal: 19, tickCoeff: 0.0952, mult: gift},
		{class: "druid", id: 48438, school: nature, manaCost: 0.23, cooldown: 6 * time.Second, ticks: 7, tickLength: time.Second, tickHeal: 98, tickCoeff: 0.115, mult: gift},
		{class: "paladin", id: 635, school: holy, manaCost: 0.29, castTime: 2500 * time.Millisecond, min: 1424, max: 1586, coeff: 1.20, mult: light},
		{class: "paladin", id: 19750, school: holy, manaCost: 0.07, castTime: 1500 * time.Millisecond, min: 450, max: 504, coeff: 1.0, mult: light},
		{class: "priest", id: 2050, school: holy, manaCost: 0.27, castTime: 2500 * time.Millisecond, min: 143, max: 165, coeff: 0.755, mult: 1},
		{class: "priest", id: 2054, school: holy, manaCost: 0.32, castTime: 3*time.Second - time.Millisecond*time.Duration(cl.byRank("priest.divine_fury", 200, 500)), min: 734, max: 826, coeff: 1.37, mult: 1},
	} {
		heal := heal
		cl.as(heal.class, func() {
			config := core.SpellConfig{
				ActionID:         core.ActionID{SpellID: heal.id},
				SpellSchool:      heal.school,
				ProcMask:         core.ProcMaskSpellHealing,
				Flags:            core.SpellFlagHelpful | core.SpellFlagAPL,
				ManaCost:         core.ManaCostOptions{BaseCost: heal.manaCost},
				Cast:             cl.castConfig(heal.castTime, 0, heal.cooldown),
				DamageMultiplier: heal.mult,
				CritMultiplier:   cl.DefaultHealingCritMultiplier(),
				ThreatMultiplier: 1,
				ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
					if target.Type == core.EnemyUnit {
						target = &cl.Unit
					}
					if heal.max > 0 {
						spell.CalcAndDealHealing(sim, target, sim.Roll(heal.min, heal.max)+heal.coeff*spell.HealingPower(target), spell.OutcomeHealingCrit)
					}
					if heal.ticks > 0 {
						spell.Hot(target).Apply(sim)
					}
				},
			}
			if heal.ticks > 0 {
				config.Hot = core.DotConfig{
					Aura:          core.Aura{Label: spellNames[heal.id]},
					NumberOfTicks: heal.ticks,
					TickLength:    heal.tickLength,
					OnSnapshot: func(_ *core.Simulation, target *core.Unit, dot *core.Dot, _ bool) {
						dot.SnapshotBaseDamage = heal.tickHeal + heal.tickCoeff*dot.Spell.HealingPower(target)
						dot.SnapshotAttackerMultiplier = dot.Spell.CasterHealingMultiplier()
					},
					OnTick: func(sim *core.Simulation, target *core.Unit, dot *core.Dot) {
						dot.CalcAndDealPeriodicSnapshotHealing(sim, target, dot.OutcomeTick)
					},
				}
			}
			cl.RegisterSpell(config)
		})
	}
}
