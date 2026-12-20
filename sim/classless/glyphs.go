package classless

import (
	"slices"
	"strings"
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
	"github.com/wowsims/wotlk/sim/druid"
)

type glyphKind int

const (
	glyphDamage glyphKind = iota
	glyphCrit
	glyphCooldown
)

type glyphEffect struct {
	kind   glyphKind
	spells []string
	value  float64
}

// Glyphs which the class code already knows, by name.
var classGlyphs = func() map[string]int32 {
	glyphs := make(map[string]int32)
	for _, names := range []map[int32]string{
		proto.DruidMajorGlyph_name, proto.DruidMinorGlyph_name,
		proto.HunterMajorGlyph_name, proto.HunterMinorGlyph_name,
		proto.MageMajorGlyph_name, proto.MageMinorGlyph_name,
		proto.PaladinMajorGlyph_name, proto.PaladinMinorGlyph_name,
		proto.PriestMajorGlyph_name, proto.PriestMinorGlyph_name,
		proto.RogueMajorGlyph_name, proto.RogueMinorGlyph_name,
		proto.ShamanMajorGlyph_name, proto.ShamanMinorGlyph_name,
		proto.WarlockMajorGlyph_name, proto.WarlockMinorGlyph_name,
		proto.WarriorMajorGlyph_name, proto.WarriorMinorGlyph_name,
	} {
		for id, name := range names {
			if id != 0 {
				glyphs[strings.ToLower(name)] = id
			}
		}
	}
	return glyphs
}()

func (cl *Classless) glyphIDs(names []string) []int32 {
	var ids []int32
	for _, name := range names {
		if id, ok := classGlyphs[key(name)]; ok {
			ids = append(ids, id)
		}
	}
	return ids
}

// GlyphSupported tells whether the simulator knows the effect of a glyph.
func GlyphSupported(name string) bool {
	k := key(name)
	_, simple := simpleGlyphs[k]
	return simple || classGlyphs[k] != 0 || codedGlyphs[k]
}

var codedGlyphs = nameSet([]string{
	"Glyph of Forged Weapon", "Glyph of Flameforged Weapon", "Glyph of Frostforged Weapon", "Glyph of Lightforged Weapon",
	"Glyph of Manaforged Weapon", "Glyph of Shadowforged Weapon", "Glyph of Stormforged Weapon",
	"Glyph of Critical Mass", "Glyph of Piercing Ice", "Glyph of Find Weakness", "Glyph of Unleashed Fury", "Glyph of Unholy Power",
	"Glyph of Demonic Tactics", "Glyph of Fierce Mind", "Glyph of Lunar Guidance", "Glyph of Careful Aim", "Glyph of Hunter vs. Wild",
	"Glyph of Weapon Command", "Glyph of Pendulum", "Glyph of Counterpoise", "Glyph of Vigor", "Glyph of Nimble Mind",
})

func (cl *Classless) applyGlyphs() {
	cl.OnSpellRegistered(func(spell *core.Spell) {
		if spell.OwnerClass == "" {
			return
		}
		name := spellKey(spell)
		for glyph := range cl.glyphs {
			for _, effect := range simpleGlyphs[glyph] {
				if !slices.ContainsFunc(effect.spells, func(s string) bool { return s == name || (s == "mangle" && strings.HasPrefix(name, s)) }) {
					continue
				}
				switch effect.kind {
				case glyphDamage:
					spell.DamageMultiplierAdditive += effect.value
				case glyphCrit:
					spell.BonusCritRating += effect.value * core.CritRatingPerCritChance
				case glyphCooldown:
					spell.CD.Duration -= time.Duration(effect.value * float64(time.Second))
				}
			}
		}
		if cl.HasDeusGlyph("Glyph of Critical Mass") && spell.SpellSchool.Matches(core.SpellSchoolFire) {
			spell.BonusCritRating += 4 * core.CritRatingPerCritChance
		}
		if cl.HasDeusGlyph("Glyph of Piercing Ice") && spell.SpellSchool.Matches(core.SpellSchoolFrost) {
			spell.DamageMultiplierAdditive += 0.02
		}
		if cl.HasDeusGlyph("Glyph of Find Weakness") && spell.OwnerClass == "rogue" {
			spell.DamageMultiplierAdditive += 0.02
		}
	})

	for _, conversion := range []struct {
		glyph    string
		from, to stats.Stat
		amount   float64
	}{
		{"Glyph of Fierce Mind", stats.Spirit, stats.SpellPower, 0.06},
		{"Glyph of Lunar Guidance", stats.Intellect, stats.SpellPower, 0.06},
		{"Glyph of Careful Aim", stats.Intellect, stats.RangedAttackPower, 0.16},
		{"Glyph of Hunter vs. Wild", stats.Stamina, stats.AttackPower, 0.06},
		{"Glyph of Hunter vs. Wild", stats.Stamina, stats.RangedAttackPower, 0.06},
	} {
		if cl.HasDeusGlyph(conversion.glyph) {
			cl.AddStatDependency(conversion.from, conversion.to, conversion.amount)
		}
	}

	if pet := cl.hunter.ActivePet(); pet != nil && cl.HasDeusGlyph("Glyph of Unleashed Fury") {
		pet.PseudoStats.DamageDealtMultiplier *= 1.06
	}
	if pet := cl.hunter.DemonPet; pet != nil {
		if cl.HasDeusGlyph("Glyph of Unholy Power") {
			pet.PseudoStats.DamageDealtMultiplier *= 1.08
		}
		if cl.HasDeusGlyph("Glyph of Demonic Tactics") {
			pet.AddStats(stats.Stats{stats.MeleeCrit: 4 * core.CritRatingPerCritChance, stats.SpellCrit: 4 * core.CritRatingPerCritChance})
		}
	}

	if cl.HasDeusGlyph("Glyph of Weapon Command") && cl.MainHand().HandType == proto.HandType_HandTypeTwoHand && !cl.HasOHWeapon() && cl.startingForm() == druid.Humanoid {
		cl.PseudoStats.MeleeSpeedMultiplier *= 1.10
		cl.AddStat(stats.Expertise, 10*core.ExpertisePerQuarterPercentReduction)
	}
	if cl.HasDeusGlyph("Glyph of Nimble Mind") && cl.Owns("Mage Armor") {
		cl.PseudoStats.CastSpeedMultiplier *= 1.05
		cl.PseudoStats.CostMultiplier -= 0.10
	}

	cl.applyForgedWeapon()
	cl.applyBalanceGlyphs()
}

// "Your melee auto attacks deal an additional 10% damage as ..."
func (cl *Classless) applyForgedWeapon() {
	for _, forged := range []struct {
		name   string
		school core.SpellSchool
		id     int32
	}{
		{"Glyph of Flameforged Weapon", core.SpellSchoolFire, 1},
		{"Glyph of Frostforged Weapon", core.SpellSchoolFrost, 2},
		{"Glyph of Lightforged Weapon", core.SpellSchoolHoly, 3},
		{"Glyph of Manaforged Weapon", core.SpellSchoolArcane, 4},
		{"Glyph of Shadowforged Weapon", core.SpellSchoolShadow, 5},
		{"Glyph of Stormforged Weapon", core.SpellSchoolNature, 6},
	} {
		if !cl.HasDeusGlyph(forged.name) {
			continue
		}
		var damage float64
		spell := cl.RegisterSpell(core.SpellConfig{
			ActionID:         core.ActionID{OtherID: proto.OtherAction_OtherActionDamageTaken, Tag: 900 + forged.id},
			SpellSchool:      forged.school,
			ProcMask:         core.ProcMaskEmpty,
			Flags:            core.SpellFlagNoOnCastComplete | core.SpellFlagIgnoreAttackerModifiers,
			DamageMultiplier: 1,
			ThreatMultiplier: 1,
			ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
				spell.CalcAndDealDamage(sim, target, damage, spell.OutcomeAlwaysHit)
			},
		})
		core.MakePermanent(cl.RegisterAura(core.Aura{
			Label: forged.name,
			OnSpellHitDealt: func(_ *core.Aura, sim *core.Simulation, hit *core.Spell, result *core.SpellResult) {
				if hit.ProcMask.Matches(core.ProcMaskMeleeWhiteHit) && result.Damage > 0 {
					damage = result.Damage * 0.10
					spell.Cast(sim, result.Target)
				}
			},
		}))
		return
	}
}

// Glyphs with one bonus above half of a resource and another one below.
func (cl *Classless) applyBalanceGlyphs() {
	watch := func(name string, isHigh func() bool, haste func(sim *core.Simulation, sign float64), crit stats.Stat) {
		if !cl.HasDeusGlyph(name) {
			return
		}
		high := cl.RegisterAura(core.Aura{
			Label:    name + " (high)",
			Duration: core.NeverExpires,
			OnGain:   func(_ *core.Aura, sim *core.Simulation) { haste(sim, 1) },
			OnExpire: func(_ *core.Aura, sim *core.Simulation) { haste(sim, -1) },
		})
		low := cl.RegisterAura(core.Aura{
			Label:    name + " (low)",
			Duration: core.NeverExpires,
			OnGain:   func(_ *core.Aura, sim *core.Simulation) { cl.AddStatDynamic(sim, crit, 3*core.CritRatingPerCritChance) },
			OnExpire: func(_ *core.Aura, sim *core.Simulation) {
				cl.AddStatDynamic(sim, crit, -3*core.CritRatingPerCritChance)
			},
		})
		cl.RegisterResetEffect(func(sim *core.Simulation) {
			core.StartPeriodicAction(sim, core.PeriodicActionOptions{
				Period:          500 * time.Millisecond,
				TickImmediately: true,
				OnAction: func(sim *core.Simulation) {
					if isHigh() {
						low.Deactivate(sim)
						high.Activate(sim)
					} else {
						high.Deactivate(sim)
						low.Activate(sim)
					}
				},
			})
		})
	}
	watch("Glyph of Pendulum", func() bool { return cl.CurrentManaPercent() > 0.5 }, func(_ *core.Simulation, sign float64) {
		cl.MultiplyCastSpeed(core.TernaryFloat64(sign > 0, 1.03, 1/1.03))
	}, stats.SpellCrit)
	watch("Glyph of Counterpoise", func() bool { return cl.CurrentRage() > 50 }, func(sim *core.Simulation, sign float64) {
		cl.MultiplyMeleeSpeed(sim, core.TernaryFloat64(sign > 0, 1.05, 1/1.05))
	}, stats.MeleeCrit)
}
