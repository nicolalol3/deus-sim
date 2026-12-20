package classless

import (
	"strconv"
	"strings"
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/stats"
	"github.com/wowsims/wotlk/sim/rogue"
)

// On Deus most talents name a school or a kind of spell instead of single spells,
// so they work on the abilities of every class. The talents in this set are hidden
// from the code of their own class and applied here to every spell.
var sharedTalents = map[string]bool{
	"priest.evangelism":          true,
	"warrior.single_minded_fury": true,
	"mage.fire_power":            true,
	"mage.critical_mass":         true,
	"mage.spell_power":           true,
	"mage.ice_shards":            true,
	"mage.arcane_focus":          true,
	"mage.arcane_power":          true,
	"mage.molten_fury":           true,
	"mage.playing_with_fire":     true,
	"mage.arcane_instability":    true,
	"mage.presence_of_mind":      true,
	"shaman.elemental_fury":      true,
	"shaman.elemental_precision": true,
	"shaman.mental_quickness":    true,
	"shaman.tidal_mastery":       true,
	"shaman.tidal_focus":         true,
	"warlock.suppression":        true,
	"warlock.shadow_mastery":     true,
	"warlock.emberstorm":         true,
	"priest.darkness":            true,
	"priest.shadow_focus":        true,
	"priest.twin_disciplines":    true,
	"priest.focused_power":       true,
	"priest.holy_specialization": true,
	"priest.shadow_power":        true,
	"paladin.benediction":        true,
	"druid.vengeance":            true,
}

func parseTalents(talentsStr string) map[string]int32 {
	talents := make(map[string]int32)
	for _, entry := range strings.Split(strings.TrimPrefix(talentsStr, core.NamedTalentsPrefix), ";") {
		if name, value, ok := strings.Cut(entry, "="); ok {
			points, _ := strconv.Atoi(value)
			talents[name] = int32(points)
		}
	}
	return talents
}

// The talents which are left to the code of each class.
func classTalentsString(talentsStr string) string {
	if !strings.HasPrefix(talentsStr, core.NamedTalentsPrefix) {
		return talentsStr
	}
	var kept []string
	for _, entry := range strings.Split(strings.TrimPrefix(talentsStr, core.NamedTalentsPrefix), ";") {
		if name, _, ok := strings.Cut(entry, "="); ok && !sharedTalents[name] {
			kept = append(kept, entry)
		}
	}
	return core.NamedTalentsPrefix + strings.Join(kept, ";")
}

func (cl *Classless) t(name string) float64 { return float64(cl.talents[name]) }

func (cl *Classless) byRank(name string, values ...float64) float64 {
	if points := cl.talents[name]; points > 0 {
		return values[min(int(points), len(values))-1]
	}
	return 0
}

func spellKey(spell *core.Spell) string { return key(spellNames[spell.ActionID.SpellID]) }

func isMagic(spell *core.Spell) bool {
	return spell.SpellSchool != core.SpellSchoolPhysical && spell.SpellSchool != core.SpellSchoolNone
}

func isHealing(spell *core.Spell) bool {
	return spell.Flags.Matches(core.SpellFlagHelpful) || spell.ProcMask.Matches(core.ProcMaskSpellHealing)
}

// Raises the bonus of critical strikes by a part of its base value.
func addCritDamage(spell *core.Spell, bonus float64) {
	if bonus == 0 || spell.CritMultiplier <= 1 {
		return
	}
	base := 0.5
	if spell.CritMultiplier >= 1.95 {
		base = 1
	}
	spell.CritMultiplier += base * bonus
}

// Runs before the talents of the single classes, so that they see the final costs.
func (cl *Classless) applySharedTalents() {
	cl.OnSpellRegistered(func(spell *core.Spell) {
		if spell.OwnerClass == "" || spell.Flags.Matches(core.SpellFlagIgnoreAttackerModifiers) {
			return
		}
		cl.modifySpell(spell)
	})

	cl.MultiplySpellDamage(1 + 0.02*cl.t("mage.playing_with_fire"))
	cl.MultiplySpellDamage(1 + 0.01*cl.t("mage.arcane_instability"))
	cl.MultiplySpellDamage(1 + 0.02*cl.t("priest.focused_power"))
	crit := cl.t("mage.arcane_instability") * core.CritRatingPerCritChance
	cl.AddStats(stats.Stats{stats.SpellCrit: crit, stats.MeleeCrit: crit})

	if pts := cl.t("shaman.mental_quickness"); pts > 0 {
		cl.AddStatDependency(stats.AttackPower, stats.SpellPower, 0.1/3*pts)
	}
	if pts := cl.t("paladin.holy_guidance"); pts > 0 {
		cl.AddStatDependency(stats.Intellect, stats.SpellPower, 0.04*pts)
	}
	if pts := cl.t("paladin.enlightened_judgements"); pts > 0 {
		cl.AddStat(stats.MeleeHit, 2*pts*core.MeleeHitRatingPerHitChance)
	}

	cl.applyMoltenFury()
	cl.registerArcanePower()
	cl.registerPresenceOfMind()
	cl.registerNaturesSwiftness()
	cl.registerDivineFavor()
	cl.registerDivineIllumination()
	cl.applyJudgementsOfThePure()
	cl.applyIllumination()
	cl.applyShadowTalents()
	cl.applyEvangelism()
	cl.applyFinisherTalents()
	cl.applyPetTalents()
}

func (cl *Classless) modifySpell(spell *core.Spell) {
	name := spellKey(spell)
	school := spell.SpellSchool
	magic := isMagic(spell)
	healing := isHealing(spell)
	instant := spell.DefaultCast.CastTime == 0
	fire := school.Matches(core.SpellSchoolFire)
	frost := school.Matches(core.SpellSchoolFrost)
	arcane := school.Matches(core.SpellSchoolArcane)
	nature := school.Matches(core.SpellSchoolNature)
	shadow := school.Matches(core.SpellSchoolShadow)
	holy := school.Matches(core.SpellSchoolHoly)

	// Costs. The reductions of several talents add up.
	var cost float64
	if arcane {
		cost += 0.01 * cl.t("mage.arcane_focus")
	}
	if shadow {
		cost += 0.2/3*cl.t("warlock.suppression") + 0.1*cl.t("priest.shadow_focus")
	}
	if instant {
		cost += 0.1*cl.t("shaman.mental_quickness") + 0.1*cl.t("paladin.benediction")
	}
	if healing {
		cost += 0.02 * cl.t("shaman.tidal_focus")
	}
	if cost > 0 {
		spell.ReduceManaCost(cost)
	}

	// Cast times.
	switch name {
	case "incinerate":
		spell.DefaultCast.CastTime -= 50 * time.Millisecond * time.Duration(cl.t("warlock.emberstorm"))
	case "exorcism", "holylight":
		spell.DefaultCast.CastTime -= time.Millisecond * time.Duration(cl.byRank("priest.divine_fury", 200, 500))
	}

	if magic {
		hit := cl.t("shaman.elemental_precision") + 2*cl.t("warlock.suppression") + 2*cl.t("priest.shadow_focus") +
			2*cl.t("paladin.enlightened_judgements")
		if arcane && spell.OwnerClass == "mage" {
			hit += cl.t("mage.arcane_focus")
		}
		spell.BonusHitRating += hit * core.SpellHitRatingPerHitChance
	}
	if fire || frost || nature {
		spell.ThreatMultiplier *= 1 - 0.1*cl.t("shaman.elemental_precision")
	}

	// Critical strikes.
	var crit, critDamage float64
	if fire {
		crit += 3 * cl.t("mage.critical_mass")
		critDamage += cl.byRank("shaman.elemental_fury", .17, .34, .50)
	}
	if frost {
		critDamage += cl.byRank("mage.ice_shards", .17, .34, .50)
	}
	if arcane {
		critDamage += cl.byRank("mage.spell_power", .17, .34, .50)
	}
	if shadow {
		critDamage += cl.byRank("priest.shadow_power", .17, .34, .50)
	}
	if nature {
		critDamage += cl.byRank("druid.vengeance", .17, .34, .50)
	}
	if nature || healing {
		crit += 2 * cl.t("shaman.tidal_mastery")
	}
	if holy {
		crit += cl.byRank("priest.holy_specialization", 2, 5) + 2*cl.t("paladin.sanctified_light")
	}
	seal := strings.HasPrefix(name, "sealof")
	if (holy && !seal) || name == "crusaderstrike" || name == "divinestorm" {
		critDamage += cl.byRank("paladin.holy_power", .13, .27, .40)
	}
	switch name {
	case "coneofcold":
		crit += 2 * cl.t("mage.incineration")
	case "shadowwordpain", "devouringplague", "vampirictouch":
		crit += 3 * cl.t("warlock.malediction")
	case "corruption", "curseofagony", "unstableaffliction":
		crit += 3 * cl.t("priest.mind_melt")
	case "shadowbolt", "haunt", "drainlife":
		crit += 2 * cl.t("priest.mind_melt")
	}
	spell.BonusCritRating += crit * core.CritRatingPerCritChance
	addCritDamage(spell, critDamage)

	// Damage and healing.
	if healing {
		spell.DamageMultiplier *= 1 + 0.02*cl.t("priest.focused_power")
		if instant {
			spell.DamageMultiplier *= 1 + 0.01*cl.t("priest.twin_disciplines")
		}
	} else if magic && spell.DamageMultiplier > 0 {
		var damage float64
		if fire {
			damage += 0.02*cl.t("mage.fire_power") + 0.02*cl.t("warlock.emberstorm")
		}
		if shadow {
			damage += 0.03*cl.t("warlock.shadow_mastery") + 0.02*cl.t("priest.darkness")
		}
		if instant && (spell.Flags.Matches(core.SpellFlagAPL) || spell.OwnerClass == "priest") {
			damage += 0.01 * cl.t("priest.twin_disciplines")
		}
		switch name {
		case "exorcism", "holyshock", "holynova":
			damage += 0.05 * cl.t("priest.searing_light")
		case "mindblast":
			damage += 0.02 * cl.t("warlock.improved_shadow_bolt")
		}
		if strings.HasPrefix(name, "judgementof") || seal {
			damage += 0.05 * cl.t("paladin.judgements_of_the_pure")
		}
		spell.DamageMultiplierAdditive += damage
	}

	cl.modifyMeleeSpell(spell, name)
}

// Rogue talents which also name druid abilities.
func (cl *Classless) modifyMeleeSpell(spell *core.Spell, name string) {
	if spell.SpellSchool != core.SpellSchoolPhysical {
		return
	}

	if spell.OwnerClass == "druid" {
		switch name {
		case "shred", "manglecat", "rake", "claw":
			spell.Flags |= rogue.SpellFlagBuilder | rogue.SpellFlagColdBlooded
			addCritDamage(spell, 0.06*cl.t("rogue.lethality"))
		case "ravage", "pounce":
			spell.Flags |= rogue.SpellFlagBuilder | rogue.SpellFlagColdBlooded
		case "ferociousbite", "rip":
			spell.Flags |= rogue.SpellFlagFinisher | rogue.SpellFlagColdBlooded
			if cl.t("rogue.surprise_attacks") > 0 {
				spell.Flags |= core.SpellFlagCannotBeDodged
			}
		}
		switch name {
		case "shred", "ravage":
			spell.DamageMultiplierAdditive += 0.1 * cl.t("rogue.opportunity")
		}
		switch name {
		case "shred", "manglecat":
			spell.DamageMultiplierAdditive += 0.1 * cl.t("rogue.surprise_attacks")
		case "ravage":
			spell.BonusCritRating += 25 * cl.t("rogue.improved_ambush") * core.CritRatingPerCritChance
		}
	}

	if spell.OwnerClass != "rogue" && spell.CritMultiplier > 1 {
		// Critical strikes deal 4% more damage in all, as in the rogue code.
		spell.CritMultiplier *= 1 + 0.04*cl.t("rogue.prey_on_the_weak")
	}
}

func (cl *Classless) applyMoltenFury() {
	pts := cl.t("mage.molten_fury")
	if pts == 0 {
		return
	}
	cl.RegisterResetEffect(func(sim *core.Simulation) {
		sim.RegisterExecutePhaseCallback(func(_ *core.Simulation, isExecute int32) {
			if isExecute == 35 {
				cl.MultiplySpellDamage(1 + 0.06*pts)
			}
		})
	})
}

func (cl *Classless) registerCooldown(config core.SpellConfig, cooldownType core.CooldownType) *core.Spell {
	config.Flags |= core.SpellFlagNoOnCastComplete | core.SpellFlagAPL
	spell := cl.RegisterSpell(config)
	cl.AddMajorCooldown(core.MajorCooldown{Spell: spell, Type: cooldownType})
	return spell
}

func (cl *Classless) registerArcanePower() {
	if cl.t("mage.arcane_power") == 0 {
		return
	}

	var affected []*core.Spell
	aura := cl.RegisterAura(core.Aura{
		Label:    "Arcane Power",
		ActionID: core.ActionID{SpellID: 12042},
		Duration: 15*time.Second + core.TernaryDuration(cl.HasDeusGlyph("Glyph of Arcane Power"), 3*time.Second, 0),
		OnInit: func(_ *core.Aura, _ *core.Simulation) {
			affected = cl.SpellsWhere(func(spell *core.Spell) bool {
				return spell.OwnerClass != "" && isMagic(spell) && !isHealing(spell) && spell.DamageMultiplier > 0 &&
					!spell.Flags.Matches(core.SpellFlagIgnoreAttackerModifiers)
			})
		},
		OnGain: func(_ *core.Aura, _ *core.Simulation) {
			for _, spell := range affected {
				spell.DamageMultiplierAdditive += 0.15
			}
		},
		OnExpire: func(_ *core.Aura, _ *core.Simulation) {
			for _, spell := range affected {
				spell.DamageMultiplierAdditive -= 0.15
			}
		},
	})
	core.RegisterPercentDamageModifierEffect(aura, 1.15)

	cl.registerCooldown(core.SpellConfig{
		ActionID: aura.ActionID,
		Cast: core.CastConfig{
			CD: core.Cooldown{
				Timer:    cl.NewTimer(),
				Duration: time.Duration(float64(2*time.Minute) * (1 - 0.15*cl.t("mage.arcane_flows"))),
			},
		},
		ApplyEffects: func(sim *core.Simulation, _ *core.Unit, _ *core.Spell) { aura.Activate(sim) },
	}, core.CooldownTypeDPS)
}

// An aura which makes the next spell of some kind instant.
func (cl *Classless) instantNextAura(label string, actionID core.ActionID, duration time.Duration, affects func(spell *core.Spell) bool) *core.Aura {
	var affected []*core.Spell
	isAffected := make(map[*core.Spell]bool)
	return cl.RegisterAura(core.Aura{
		Label:    label,
		ActionID: actionID,
		Duration: duration,
		OnInit: func(_ *core.Aura, _ *core.Simulation) {
			affected = cl.SpellsWhere(func(spell *core.Spell) bool {
				castTime := spell.DefaultCast.CastTime
				return spell.Flags.Matches(core.SpellFlagAPL) && castTime > 0 && castTime < 10*time.Second && affects(spell)
			})
			for _, spell := range affected {
				isAffected[spell] = true
			}
		},
		OnGain: func(_ *core.Aura, _ *core.Simulation) {
			for _, spell := range affected {
				spell.CastTimeMultiplier -= 1
			}
		},
		OnExpire: func(_ *core.Aura, _ *core.Simulation) {
			for _, spell := range affected {
				spell.CastTimeMultiplier += 1
			}
		},
		OnCastComplete: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell) {
			if isAffected[spell] && spell.CurCast.CastTime == 0 {
				aura.Deactivate(sim)
			}
		},
	})
}

func (cl *Classless) registerPresenceOfMind() {
	if cl.t("mage.presence_of_mind") == 0 {
		return
	}
	aura := cl.instantNextAura("Presence of Mind", core.ActionID{SpellID: 12043}, core.NeverExpires, func(spell *core.Spell) bool {
		return !isHealing(spell)
	})
	cl.registerCooldown(core.SpellConfig{
		ActionID: aura.ActionID,
		Cast: core.CastConfig{
			CD: core.Cooldown{
				Timer:    cl.NewTimer(),
				Duration: time.Duration(float64(90*time.Second) * (1 - 0.15*cl.t("mage.arcane_flows"))),
			},
		},
		ApplyEffects: func(sim *core.Simulation, _ *core.Unit, _ *core.Spell) {
			aura.Activate(sim)
			if cl.mage.ArcanePotencyAura != nil {
				cl.mage.ArcanePotencyAura.Activate(sim)
			}
		},
	}, core.CooldownTypeDPS)
}

func (cl *Classless) registerNaturesSwiftness() {
	if cl.t("druid.natures_swiftness") == 0 {
		return
	}
	aura := cl.instantNextAura("Nature's Swiftness", core.ActionID{SpellID: 17116}, core.NeverExpires, func(spell *core.Spell) bool {
		return spell.SpellSchool.Matches(core.SpellSchoolNature)
	})
	cl.registerCooldown(core.SpellConfig{
		ActionID: aura.ActionID,
		Cast: core.CastConfig{
			CD: core.Cooldown{Timer: cl.NewTimer(), Duration: time.Minute},
		},
		ApplyEffects: func(sim *core.Simulation, _ *core.Unit, _ *core.Spell) { aura.Activate(sim) },
	}, core.CooldownTypeDPS)
}

func (cl *Classless) registerDivineFavor() {
	if cl.t("paladin.divine_favor") == 0 {
		return
	}
	var affected []*core.Spell
	aura := cl.RegisterAura(core.Aura{
		Label:    "Divine Favor",
		ActionID: core.ActionID{SpellID: 20216},
		Duration: core.NeverExpires,
		OnInit: func(_ *core.Aura, _ *core.Simulation) {
			affected = cl.SpellsWhere(func(spell *core.Spell) bool {
				return spell.Flags.Matches(core.SpellFlagAPL) && spell.SpellSchool.Matches(core.SpellSchoolHoly) && spell.CritMultiplier > 1
			})
		},
		OnGain: func(_ *core.Aura, _ *core.Simulation) {
			for _, spell := range affected {
				spell.BonusCritRating += 100 * core.CritRatingPerCritChance
			}
		},
		OnExpire: func(_ *core.Aura, _ *core.Simulation) {
			for _, spell := range affected {
				spell.BonusCritRating -= 100 * core.CritRatingPerCritChance
			}
		},
	})
	spend := func(_ *core.Aura, sim *core.Simulation, spell *core.Spell, _ *core.SpellResult) {
		for _, other := range affected {
			if other == spell {
				aura.Deactivate(sim)
				return
			}
		}
	}
	aura.OnSpellHitDealt = spend
	aura.OnHealDealt = spend

	cl.registerCooldown(core.SpellConfig{
		ActionID: aura.ActionID,
		ManaCost: core.ManaCostOptions{BaseCost: 0.03},
		Cast: core.CastConfig{
			CD: core.Cooldown{Timer: cl.NewTimer(), Duration: time.Minute},
		},
		ApplyEffects: func(sim *core.Simulation, _ *core.Unit, _ *core.Spell) { aura.Activate(sim) },
	}, core.CooldownTypeDPS)
}

func (cl *Classless) registerDivineIllumination() {
	if cl.t("paladin.divine_illumination") == 0 {
		return
	}
	aura := cl.RegisterAura(core.Aura{
		Label:    "Divine Illumination",
		ActionID: core.ActionID{SpellID: 31842},
		Duration: 15 * time.Second,
		OnGain:   func(_ *core.Aura, _ *core.Simulation) { cl.PseudoStats.CostMultiplier -= 0.5 },
		OnExpire: func(_ *core.Aura, _ *core.Simulation) { cl.PseudoStats.CostMultiplier += 0.5 },
	})
	cl.registerCooldown(core.SpellConfig{
		ActionID: aura.ActionID,
		Cast: core.CastConfig{
			CD: core.Cooldown{Timer: cl.NewTimer(), Duration: 90 * time.Second},
		},
		ApplyEffects: func(sim *core.Simulation, _ *core.Unit, _ *core.Spell) { aura.Activate(sim) },
	}, core.CooldownTypeMana)
}

func (cl *Classless) applyJudgementsOfThePure() {
	pts := cl.t("paladin.judgements_of_the_pure")
	if pts == 0 {
		return
	}
	haste := 1 + 0.03*pts
	aura := cl.RegisterAura(core.Aura{
		Label:    "Judgements of the Pure",
		ActionID: core.ActionID{SpellID: 54153},
		Duration: time.Minute,
		OnGain: func(_ *core.Aura, sim *core.Simulation) {
			cl.MultiplyCastSpeed(haste)
			cl.MultiplyMeleeSpeed(sim, haste)
		},
		OnExpire: func(_ *core.Aura, sim *core.Simulation) {
			cl.MultiplyCastSpeed(1 / haste)
			cl.MultiplyMeleeSpeed(sim, 1/haste)
		},
	})
	core.MakePermanent(cl.RegisterAura(core.Aura{
		Label: "Judgements of the Pure Trigger",
		OnCastComplete: func(_ *core.Aura, sim *core.Simulation, spell *core.Spell) {
			if spell == cl.paladin.JudgementOfWisdom || spell == cl.paladin.JudgementOfLight {
				aura.Activate(sim)
			}
		},
	}))
}

func (cl *Classless) applyIllumination() {
	pts := cl.t("paladin.illumination")
	if pts == 0 {
		return
	}
	metrics := cl.NewManaMetrics(core.ActionID{SpellID: 20272})
	trigger := func(_ *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
		if !spell.SpellSchool.Matches(core.SpellSchoolHoly) || !result.Outcome.Matches(core.OutcomeCrit) || spell.BaseManaCost() == 0 {
			return
		}
		if pts >= 2 || sim.Proc(0.5*pts, "Illumination") {
			cl.AddMana(sim, 0.3*spell.BaseManaCost(), metrics)
		}
	}
	core.MakePermanent(cl.RegisterAura(core.Aura{
		Label:           "Illumination",
		OnSpellHitDealt: trigger,
		OnHealDealt:     trigger,
	}))
}

// Shadow talents of priests and warlocks work on the spells of both.
func (cl *Classless) applyShadowTalents() {
	if cl.t("warlock.shadow_embrace") > 0 || cl.t("warlock.haunt") > 0 {
		cl.OnSpellRegistered(func(spell *core.Spell) {
			switch spellKey(spell) {
			case "shadowwordpain", "devouringplague", "vampirictouch", "mindflay", "drainlife", "blackarrow", "curseofagony", "curseofdoom":
				if spell.SpellSchool.Matches(core.SpellSchoolShadow) {
					spell.Flags |= core.SpellFlagHauntSE
				}
			}
		})
	}

	cl.priest.ExtraMindBlastCoeff = 0.01 * cl.t("warlock.everlasting_affliction")
	everlasting := cl.t("warlock.everlasting_affliction") > 0
	weaving := cl.t("priest.shadow_weaving") > 0
	if everlasting || weaving {
		core.MakePermanent(cl.RegisterAura(core.Aura{
			Label: "Shared Shadow Talents",
			OnSpellHitDealt: func(_ *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
				if !result.Landed() || !spell.SpellSchool.Matches(core.SpellSchoolShadow) {
					return
				}
				// Priest spells add their own stack.
				if weaving && spell.OwnerClass != "priest" && spell.IsOffensiveMagic() {
					cl.priest.AddShadowWeavingStack(sim)
				}
				if everlasting {
					switch spellKey(spell) {
					case "mindblast", "drainlife":
						cl.warlock.RefreshCorruption(sim, result.Target)
					}
				}
			},
		}))
	}

	if pts := cl.t("warlock.improved_shadow_bolt"); pts > 0 {
		debuffs := cl.NewEnemyAuraArray(func(target *core.Unit) *core.Aura { return core.ShadowMasteryAura(target) })
		core.MakePermanent(cl.RegisterAura(core.Aura{
			Label: "Improved Shadow Bolt (Mind Blast)",
			OnSpellHitDealt: func(_ *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
				if spell == cl.priest.MindBlast && result.Landed() && sim.Proc(0.5*pts, "ISB") {
					debuffs.Get(result.Target).Activate(sim)
				}
			},
		}))
	}
}

func (cl *Classless) applyEvangelism() {
	pts := cl.t("priest.evangelism")
	if !cl.Owns("Evangelism") && pts == 0 {
		return
	}
	pts = max(pts, 1)

	var affected []*core.Spell
	evangelism := cl.RegisterAura(core.Aura{
		Label:     "Evangelism",
		ActionID:  core.ActionID{SpellID: 208043, Tag: 1},
		Duration:  20 * time.Second,
		MaxStacks: 5,
		OnInit: func(_ *core.Aura, _ *core.Simulation) {
			affected = cl.SpellsWhere(func(spell *core.Spell) bool {
				switch spellKey(spell) {
				case "smite", "holyfire", "penance":
					return !isHealing(spell)
				}
				return false
			})
		},
		OnStacksChange: func(_ *core.Aura, _ *core.Simulation, oldStacks int32, newStacks int32) {
			diff := float64(newStacks - oldStacks)
			for _, spell := range affected {
				spell.DamageMultiplierAdditive += 0.02 * pts * diff
				spell.CostMultiplier -= 0.03 * pts * diff
			}
		},
	})

	var periodic []*core.Spell
	dark := cl.RegisterAura(core.Aura{
		Label:     "Dark Evangelism",
		ActionID:  core.ActionID{SpellID: 208043, Tag: 2},
		Duration:  20 * time.Second,
		MaxStacks: 5,
		OnInit: func(_ *core.Aura, _ *core.Simulation) {
			periodic = cl.SpellsWhere(func(spell *core.Spell) bool {
				return spell.OwnerClass != "" && spell.SpellSchool.Matches(core.SpellSchoolShadow) && spell.HasDots()
			})
		},
		OnStacksChange: func(_ *core.Aura, _ *core.Simulation, oldStacks int32, newStacks int32) {
			for _, spell := range periodic {
				spell.DamageMultiplierAdditive += 0.01 * pts * float64(newStacks-oldStacks)
			}
		},
	})

	core.MakePermanent(cl.RegisterAura(core.Aura{
		Label: "Evangelism Trigger",
		OnCastComplete: func(_ *core.Aura, sim *core.Simulation, spell *core.Spell) {
			if !spell.Flags.Matches(core.SpellFlagAPL) {
				return
			}
			switch spellKey(spell) {
			case "smite", "holyfire", "penance":
				evangelism.Activate(sim)
				evangelism.AddStack(sim)
			case "mindflay":
				dark.Activate(sim)
				dark.AddStack(sim)
			}
		},
	}))
}

// Druid finishing moves also use rogue talents, and can make the next spell instant.
func (cl *Classless) applyFinisherTalents() {
	chance := core.ByRank(int32(cl.t("druid.predatory_strikes")), 0.07, 0.13, 0.20)
	var aura *core.Aura
	if chance > 0 {
		aura = cl.instantNextAura("Predator's Swiftness", core.ActionID{SpellID: 69369}, 8*time.Second, func(_ *core.Spell) bool { return true })
	}
	cl.druid.OnFinisher = func(sim *core.Simulation, points int32) {
		cl.rogue.ApplyFinisherTalents(sim, points)
		if aura != nil && sim.Proc(chance*float64(points), "Predatory Strikes") {
			aura.Activate(sim)
		}
	}
}

// Talents which improve "your pet" work on hunter pets and on demons.
func (cl *Classless) applyPetTalents() {
	pet := cl.hunter.ActivePet()
	if pet == nil {
		return // Demons are handled in the warlock and hunter code.
	}

	if pts := cl.t("warlock.fel_vitality"); pts > 0 {
		pet.MultiplyStat(stats.Stamina, 1+0.1*pts)
		pet.MultiplyStat(stats.Intellect, 1+0.1*pts)
	}
	if pts := cl.t("warlock.demonic_tactics"); pts > 0 {
		pet.AddStats(stats.Stats{
			stats.MeleeCrit: 2 * pts * core.CritRatingPerCritChance,
			stats.SpellCrit: 2 * pts * core.CritRatingPerCritChance,
		})
	}
	demonicKnowledge := 0.04 * cl.t("warlock.demonic_knowledge")
	if demonicKnowledge == 0 {
		return
	}
	var spellPower float64
	cl.Env.RegisterPostFinalizeEffect(func() {
		cl.RegisterPrepullAction(-999*time.Second, func(sim *core.Simulation) {
			bonus := demonicKnowledge*(pet.GetStat(stats.Stamina)+pet.GetStat(stats.Intellect)) - spellPower
			if bonus != 0 {
				cl.AddStatDynamic(sim, stats.SpellPower, bonus)
				spellPower += bonus
			}
		})
	})
}

// Runs before the pets read the stats of their owner.
func (cl *Classless) setupDemonTalents() {
	cl.warlock.PetShadowMastery = cl.t("warlock.shadow_mastery")
	if pts := cl.talents["hunter.hunter_vs_wild"]; pts > 0 {
		cl.warlock.PetAPPerStamina = core.ByRank(pts, 0.07, 0.14, 0.20)
	}
	if cl.warlock.Pet != nil {
		cl.hunter.DemonPet = &cl.warlock.Pet.Character
	}
	cl.hunter.PetCritInheritance = 0.1 * cl.t("warlock.improved_demonic_tactics")
}
