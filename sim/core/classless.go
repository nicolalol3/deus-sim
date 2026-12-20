package core

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/wowsims/wotlk/sim/core/stats"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// A talents string starting with this prefix lists talents by name instead of by
// position: "classless:warrior.flurry=5;mage.ignite=3".
const NamedTalentsPrefix = "classless:"

// ClasslessState holds what is needed for one character to carry the spells of
// every class at once. It is nil for pets, targets and single class characters.
type ClasslessState struct {
	Agent Agent

	// Class whose code is currently registering spells, empty for shared code.
	CurrentClass string

	// Whether the character learned the ability this spell belongs to.
	OwnsSpell func(class string, actionID ActionID) bool

	// Player-castable spells which were registered but not learned.
	NotOwned map[ActionID]bool
}

func (cs *ClasslessState) blocked(actionID ActionID) bool {
	if cs == nil || cs.CurrentClass == "" || cs.OwnsSpell == nil {
		return false
	}
	return !cs.OwnsSpell(cs.CurrentClass, actionID)
}

// Spells of unlearned abilities stay registered, because talents refer to them,
// but they can never be cast.
func (cs *ClasslessState) filterSpell(config *SpellConfig) {
	if cs == nil || !config.Flags.Matches(SpellFlagAPL) || !cs.blocked(config.ActionID) {
		return
	}
	config.Flags &^= SpellFlagAPL
	config.ExtraCastCondition = func(_ *Simulation, _ *Unit) bool { return false }
	cs.NotOwned[config.ActionID] = true
}

func (character *Character) IsClassless() bool {
	return character.Classless != nil
}

func (character *Character) SetExtraGlyphs(glyphs []int32) {
	character.extraGlyphs = glyphs
}

// Fills talents given by name. The message name ("WarriorTalents") gives the class.
func fillNamedTalents(data protoreflect.Message, talentsStr string) {
	class := strings.ToLower(strings.TrimSuffix(string(data.Descriptor().Name()), "Talents"))
	for _, entry := range strings.Split(strings.TrimPrefix(talentsStr, NamedTalentsPrefix), ";") {
		name, value, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		entryClass, field, ok := strings.Cut(name, ".")
		if !ok || entryClass != class {
			continue
		}
		fd := data.Descriptor().Fields().ByName(protoreflect.Name(field))
		if fd == nil {
			panic(fmt.Sprintf("Unknown %s talent: %s", class, field))
		}
		points, err := strconv.Atoi(value)
		if err != nil {
			panic(fmt.Sprintf("Invalid points for talent %s: %s", name, value))
		}
		if fd.Kind() == protoreflect.BoolKind {
			data.Set(fd, protoreflect.ValueOfBool(points > 0))
		} else {
			data.Set(fd, protoreflect.ValueOfInt32(int32(points)))
		}
	}
}

// SetClasslessBaseStats sets the values a naked classless character starts from.
func (character *Character) SetClasslessBaseStats(baseMana float64) {
	base := stats.Stats{stats.Mana: baseMana}
	character.baseStats = character.baseStats.Add(base)
	character.AddStats(base)
}

// IsOffensiveMagic tells whether a spell deals magic damage and counts as a spell for procs.
func (spell *Spell) IsOffensiveMagic() bool {
	return spell.ProcMask.Matches(ProcMaskSpellDamage) && !spell.Flags.Matches(SpellFlagHelpful) &&
		spell.SpellSchool != SpellSchoolPhysical && spell.DamageMultiplier > 0
}

// SpellsWhere returns the registered spells which satisfy the condition.
func (unit *Unit) SpellsWhere(filter func(spell *Spell) bool) []*Spell {
	return FilterSlice(unit.Spellbook, filter)
}

// MultiplySpellDamage changes the damage of every magic school.
func (unit *Unit) MultiplySpellDamage(multiplier float64) {
	for school := stats.SchoolIndexArcane; school < stats.SchoolLen; school++ {
		if school != stats.SchoolIndexPhysical {
			unit.PseudoStats.SchoolDamageDealtMultiplier[school] *= multiplier
		}
	}
}
