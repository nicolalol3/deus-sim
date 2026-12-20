package classless

import (
	"cmp"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

func sorted(names []string) []string {
	slices.Sort(names)
	return names
}

// CooldownsLine is the rotation line which uses every cooldown that has no line of its own.
const CooldownsLine = "Cooldowns"

// spellInfo describes an ability the character can use, for the rotation.
type spellInfo struct {
	name  string
	id    core.ActionID
	class string

	dot        bool
	selfAura   bool
	targetAura bool
	shield     bool
	finisher   bool
	nextSwing  bool
	cooldown   bool // Used by the "Cooldowns" line.
	helpful    bool
	channeled  bool
	offGCD     bool
	castTime   time.Duration
	cd         time.Duration
	duration   time.Duration
	rage       bool
	energy     bool
}

// spellBook is what the rotation of a given setup can use.
type spellBook struct {
	spells []*spellInfo
	byName map[string]*spellInfo
	// Buffs and debuffs, by name.
	selfAuras   map[string]core.ActionID
	targetAuras map[string]core.ActionID
}

var finishers = nameSet([]string{"Eviscerate", "Envenom", "Rupture", "Slice and Dice", "Expose Armor", "Savage Roar", "Rip", "Ferocious Bite", "Maim", "Kidney Shot", "Deadly Throw"})
var nextSwings = nameSet([]string{"Heroic Strike", "Cleave", "Maul", "Raptor Strike"})

// ActionName is the name shown for an action in the results.
func ActionName(id core.ActionID) string {
	switch {
	case id.SpellID >= itemEffectIDBase:
		return "Item effect"
	case id.ItemID != 0:
		if name, ok := itemNames[id.ItemID]; ok {
			return name
		}
		return fmt.Sprintf("Item %d", id.ItemID)
	case id.SpellID == 53007 && id.Tag == 1:
		return "Penance (heal)"
	case id.SpellID == 208038 && id.Tag == 1:
		return "Dark Archangel"
	case id.SpellID != 0:
		if name, ok := extraNames[id.SpellID]; ok {
			return name
		}
		if name, ok := spellNames[id.SpellID]; ok {
			return name
		}
		return fmt.Sprintf("Spell %d", id.SpellID)
	}
	name := strings.TrimPrefix(id.OtherID.String(), "OtherAction")
	switch name {
	case "Attack":
		return "Auto attack"
	case "Shoot":
		return "Auto Shot"
	}
	return name
}

// Builds the character once, to see which abilities and buffs it has.
func (plan *Plan) probe(raid *proto.Raid) (book *spellBook, err error) {
	raid = withRotation(raid, &proto.APLRotation{Type: proto.APLRotation_TypeAPL})
	defer func() {
		if problem := recover(); problem != nil {
			err = fmt.Errorf("this build could not be simulated: %v", problem)
		}
	}()
	env, _, _ := core.NewEnvironment(raid, plan.encounter, false)
	cl := env.Raid.Parties[0].Players[0].(*Classless)
	target := cl.CurrentTarget

	book = &spellBook{byName: map[string]*spellInfo{}, selfAuras: map[string]core.ActionID{}, targetAuras: map[string]core.ActionID{}}
	addAuras := func(unit *core.Unit, names map[string]core.ActionID) {
		for _, aura := range unit.GetAuras() {
			id := aura.ActionID
			if id.IsEmptyAction() {
				continue
			}
			for _, name := range []string{aura.Label, ActionName(id)} {
				if _, ok := names[key(name)]; !ok {
					names[key(name)] = id
				}
			}
		}
	}
	addAuras(&cl.Unit, book.selfAuras)
	addAuras(target, book.targetAuras)

	seen := map[core.ActionID]bool{}
	for _, spell := range cl.Spellbook {
		id := spell.ActionID
		if !spell.Flags.Matches(core.SpellFlagAPL|core.SpellFlagMCD) || seen[id] || id.IsEmptyAction() {
			continue
		}
		seen[id] = true
		info := &spellInfo{
			name: ActionName(id), id: id, class: spell.OwnerClass,
			dot:       spell.HasDots() || spell.AOEDot() != nil,
			cooldown:  spell.Flags.Matches(core.SpellFlagMCD),
			helpful:   spell.Flags.Matches(core.SpellFlagHelpful),
			channeled: spell.Flags.Matches(core.SpellFlagChanneled),
			offGCD:    spell.DefaultCast.GCD == 0 && spell.DefaultCast.CastTime == 0,
			castTime:  spell.DefaultCast.CastTime,
			cd:        max(spell.CD.Duration, spell.SharedCD.Duration),
		}
		if spell.ResourceMetrics != nil {
			info.rage = spell.ResourceMetrics.Type == proto.ResourceType_ResourceTypeRage
			info.energy = spell.ResourceMetrics.Type == proto.ResourceType_ResourceTypeEnergy
		}
		info.finisher = finishers[key(info.name)]
		info.nextSwing = nextSwings[key(info.name)]
		if id.SpellID >= itemEffectIDBase {
			info.name = cl.Options.ItemEffects[id.SpellID-itemEffectIDBase].Name
		}
		if aura := cl.GetAuraByID(id); aura != nil {
			info.selfAura, info.duration = true, aura.Duration
		}
		if aura := target.GetAuraByID(id); aura != nil && !info.dot {
			info.targetAura, info.duration = true, aura.Duration
		}
		base := info.name
		for n := 2; book.byName[key(info.name)] != nil; n++ {
			info.name = fmt.Sprintf("%s (%d)", base, n)
		}
		book.byName[key(info.name)] = info
		book.spells = append(book.spells, info)
	}
	return book, nil
}

func (info *spellInfo) protoID() *proto.ActionID { return info.id.ToProto() }

func constant(text string) *proto.APLValue {
	return &proto.APLValue{Value: &proto.APLValue_Const{Const: &proto.APLValueConst{Val: text}}}
}

func not(value *proto.APLValue) *proto.APLValue {
	return &proto.APLValue{Value: &proto.APLValue_Not{Not: &proto.APLValueNot{Val: value}}}
}

func compare(left *proto.APLValue, operator string, right *proto.APLValue) *proto.APLValue {
	op := map[string]proto.APLValueCompare_ComparisonOperator{
		"=": proto.APLValueCompare_OpEq, "!=": proto.APLValueCompare_OpNe, "<": proto.APLValueCompare_OpLt, "<=": proto.APLValueCompare_OpLe,
		">": proto.APLValueCompare_OpGt, ">=": proto.APLValueCompare_OpGe,
	}[operator]
	return &proto.APLValue{Value: &proto.APLValue_Cmp{Cmp: &proto.APLValueCompare{Op: op, Lhs: left, Rhs: right}}}
}

var currentTarget = &proto.UnitReference{Type: proto.UnitReference_CurrentTarget}

func auraActive(id core.ActionID, unit *proto.UnitReference) *proto.APLValue {
	return &proto.APLValue{Value: &proto.APLValue_AuraIsActive{AuraIsActive: &proto.APLValueAuraIsActive{AuraId: id.ToProto(), SourceUnit: unit}}}
}
func auraRemaining(id core.ActionID, unit *proto.UnitReference) *proto.APLValue {
	return &proto.APLValue{Value: &proto.APLValue_AuraRemainingTime{AuraRemainingTime: &proto.APLValueAuraRemainingTime{AuraId: id.ToProto(), SourceUnit: unit}}}
}
func auraStacks(id core.ActionID, unit *proto.UnitReference) *proto.APLValue {
	return &proto.APLValue{Value: &proto.APLValue_AuraNumStacks{AuraNumStacks: &proto.APLValueAuraNumStacks{AuraId: id.ToProto(), SourceUnit: unit}}}
}

// The effect of the ability itself: a damage over time, a debuff or a buff.
func (info *spellInfo) effect() (active *proto.APLValue, remaining *proto.APLValue, stacks *proto.APLValue) {
	switch {
	case info.dot:
		return &proto.APLValue{Value: &proto.APLValue_DotIsActive{DotIsActive: &proto.APLValueDotIsActive{SpellId: info.protoID()}}},
			&proto.APLValue{Value: &proto.APLValue_DotRemainingTime{DotRemainingTime: &proto.APLValueDotRemainingTime{SpellId: info.protoID()}}}, nil
	case info.targetAura:
		return auraActive(info.id, currentTarget), auraRemaining(info.id, currentTarget), auraStacks(info.id, currentTarget)
	case info.selfAura:
		return auraActive(info.id, nil), auraRemaining(info.id, nil), auraStacks(info.id, nil)
	}
	return nil, nil, nil
}

// condition turns text such as "missing and mana>20" into a condition of the engine.
// See docs/AI-GUIDE.md for the whole list.
func (book *spellBook) condition(info *spellInfo, text string) (*proto.APLValue, error) {
	text = strings.TrimSpace(text)
	if text == "" || text == "always" {
		return nil, nil
	}
	if parts := splitWords(text, "or"); len(parts) > 1 {
		values, err := book.conditions(info, parts)
		return &proto.APLValue{Value: &proto.APLValue_Or{Or: &proto.APLValueOr{Vals: values}}}, err
	}
	if parts := splitWords(strings.ReplaceAll(text, "&", " and "), "and"); len(parts) > 1 {
		values, err := book.conditions(info, parts)
		return &proto.APLValue{Value: &proto.APLValue_And{And: &proto.APLValueAnd{Vals: values}}}, err
	}
	if rest, ok := strings.CutPrefix(text, "not "); ok {
		value, err := book.condition(info, rest)
		return not(value), err
	}

	left, operator, right := text, "", ""
	for _, candidate := range []string{">=", "<=", "!=", ">", "<", "="} {
		if before, after, ok := strings.Cut(text, candidate); ok {
			left, operator, right = strings.TrimSpace(before), candidate, strings.TrimSpace(after)
			break
		}
	}
	what, name, _ := strings.Cut(left, ":")
	what, name = key(what), strings.TrimSpace(name)

	unknown := func(kind string) error { return fmt.Errorf("unknown %s %q in the condition %q", kind, name, text) }
	seconds := func(value *proto.APLValue) (*proto.APLValue, error) {
		if operator == "" {
			return nil, fmt.Errorf("the condition %q needs a comparison, such as <3", text)
		}
		number, err := strconv.ParseFloat(strings.TrimSuffix(right, "s"), 64)
		return compare(value, operator, constant(fmt.Sprintf("%gs", number))), err
	}
	number := func(value *proto.APLValue, percent bool) (*proto.APLValue, error) {
		if operator == "" {
			return nil, fmt.Errorf("the condition %q needs a comparison, such as >=5", text)
		}
		amount, err := strconv.ParseFloat(strings.TrimSuffix(right, "%"), 64)
		if percent {
			return compare(value, operator, constant(fmt.Sprintf("%g%%", amount))), err
		}
		return compare(value, operator, constant(fmt.Sprintf("%g", amount))), err
	}

	switch what {
	case "missing", "active", "stacks", "remaining":
		active, remaining, stacks := info.effect()
		if active == nil && name == "" {
			return nil, fmt.Errorf("%s leaves no effect, so %q cannot be used", info.name, text)
		}
		if name != "" { // stacks:Arcane Blast>=3
			id, unit := book.selfAuras[key(name)], (*proto.UnitReference)(nil)
			if id.IsEmptyAction() {
				id, unit = book.targetAuras[key(name)], currentTarget
			}
			if id.IsEmptyAction() {
				return nil, unknown("buff")
			}
			active, remaining, stacks = auraActive(id, unit), auraRemaining(id, unit), auraStacks(id, unit)
		}
		switch what {
		case "missing":
			if operator != "" {
				return seconds(remaining)
			}
			return not(active), nil
		case "active":
			return active, nil
		case "remaining":
			return seconds(remaining)
		}
		if stacks == nil {
			return nil, fmt.Errorf("%s has no stacks", info.name)
		}
		return number(stacks, false)
	case "buff", "nobuff", "debuff", "nodebuff":
		auras, unit := book.selfAuras, (*proto.UnitReference)(nil)
		if strings.HasSuffix(what, "debuff") {
			auras, unit = book.targetAuras, currentTarget
		}
		id, ok := auras[key(name)]
		if !ok {
			return nil, unknown("buff")
		}
		if strings.HasPrefix(what, "no") {
			return not(auraActive(id, unit)), nil
		}
		return auraActive(id, unit), nil
	case "dot", "nodot", "ready", "cooldown", "cancast", "casttime":
		other := info
		if name != "" {
			if other = book.byName[key(name)]; other == nil {
				return nil, unknown("ability")
			}
		}
		switch what {
		case "dot", "nodot":
			if !other.dot {
				return nil, fmt.Errorf("%s is not a damage over time effect", other.name)
			}
			active, remaining, _ := other.effect()
			if operator != "" {
				return seconds(remaining)
			}
			if what == "nodot" {
				return not(active), nil
			}
			return active, nil
		case "ready":
			return &proto.APLValue{Value: &proto.APLValue_SpellIsReady{SpellIsReady: &proto.APLValueSpellIsReady{SpellId: other.protoID()}}}, nil
		case "cancast":
			return &proto.APLValue{Value: &proto.APLValue_SpellCanCast{SpellCanCast: &proto.APLValueSpellCanCast{SpellId: other.protoID()}}}, nil
		case "cooldown":
			return seconds(&proto.APLValue{Value: &proto.APLValue_SpellTimeToReady{SpellTimeToReady: &proto.APLValueSpellTimeToReady{SpellId: other.protoID()}}})
		}
		return seconds(&proto.APLValue{Value: &proto.APLValue_SpellCastTime{SpellCastTime: &proto.APLValueSpellCastTime{SpellId: other.protoID()}}})
	case "instant":
		if key(info.name) == "pyroblast" {
			// Hot Streak only acts when the cast starts, the cast time does not show it.
			return auraActive(core.ActionID{SpellID: 44448}, nil), nil
		}
		castTime := &proto.APLValue{Value: &proto.APLValue_SpellCastTime{SpellCastTime: &proto.APLValueSpellCastTime{SpellId: info.protoID()}}}
		return compare(castTime, "<=", constant("0.1s")), nil
	case "cp", "combopoints":
		return number(&proto.APLValue{Value: &proto.APLValue_CurrentComboPoints{CurrentComboPoints: &proto.APLValueCurrentComboPoints{}}}, false)
	case "rage":
		return number(&proto.APLValue{Value: &proto.APLValue_CurrentRage{CurrentRage: &proto.APLValueCurrentRage{}}}, false)
	case "energy":
		return number(&proto.APLValue{Value: &proto.APLValue_CurrentEnergy{CurrentEnergy: &proto.APLValueCurrentEnergy{}}}, false)
	case "mana":
		return number(&proto.APLValue{Value: &proto.APLValue_CurrentManaPercent{CurrentManaPercent: &proto.APLValueCurrentManaPercent{}}}, true)
	case "health":
		return number(&proto.APLValue{Value: &proto.APLValue_CurrentHealthPercent{CurrentHealthPercent: &proto.APLValueCurrentHealthPercent{}}}, true)
	case "targets":
		return number(&proto.APLValue{Value: &proto.APLValue_NumberTargets{NumberTargets: &proto.APLValueNumberTargets{}}}, false)
	case "time":
		return seconds(&proto.APLValue{Value: &proto.APLValue_CurrentTime{CurrentTime: &proto.APLValueCurrentTime{}}})
	case "timeleft":
		return seconds(&proto.APLValue{Value: &proto.APLValue_RemainingTime{RemainingTime: &proto.APLValueRemainingTime{}}})
	case "execute20", "execute25", "execute35":
		threshold := proto.APLValueIsExecutePhase_ExecutePhaseThreshold(proto.APLValueIsExecutePhase_ExecutePhaseThreshold_value["E"+what[len(what)-2:]])
		return &proto.APLValue{Value: &proto.APLValue_IsExecutePhase{IsExecutePhase: &proto.APLValueIsExecutePhase{Threshold: threshold}}}, nil
	}
	return nil, fmt.Errorf("unknown condition %q", text)
}

// Finds names such as "Slice and Dice", which look like two conditions.
var namesWithAnd = sync.OnceValue(func() *regexp.Regexp {
	names := map[string]bool{}
	for _, list := range []map[int32]string{spellNames, extraNames} {
		for _, name := range list {
			if strings.Contains(name, " and ") || strings.Contains(name, " or ") {
				names[regexp.QuoteMeta(name)] = true
			}
		}
	}
	return regexp.MustCompile("(?i)" + strings.Join(sorted(slices.Collect(maps.Keys(names))), "|"))
})

func protectNames(text string) string {
	return namesWithAnd().ReplaceAllStringFunc(text, func(name string) string { return strings.ReplaceAll(name, " ", "") })
}

func splitWords(text string, word string) []string {
	var parts []string
	for _, part := range strings.Split(text, " "+word+" ") {
		if part = strings.TrimSpace(part); part != "" {
			parts = append(parts, part)
		}
	}
	return parts
}

func (book *spellBook) conditions(info *spellInfo, parts []string) ([]*proto.APLValue, error) {
	var values []*proto.APLValue
	for _, part := range parts {
		value, err := book.condition(info, part)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, nil
}

// rotation turns the lines of a priority list into a rotation of the engine.
func (book *spellBook) rotation(lines []RotationLine) (*proto.APLRotation, error) {
	rotation := &proto.APLRotation{Type: proto.APLRotation_TypeAPL}
	for _, line := range lines {
		if strings.EqualFold(line.Spell, CooldownsLine) {
			rotation.PriorityList = append(rotation.PriorityList, &proto.APLListItem{Action: &proto.APLAction{
				Action: &proto.APLAction_AutocastOtherCooldowns{AutocastOtherCooldowns: &proto.APLActionAutocastOtherCooldowns{}},
			}})
			continue
		}
		info := book.byName[key(line.Spell)]
		if info == nil {
			return nil, fmt.Errorf("the rotation uses %q, which this character cannot use. It can use: %s", line.Spell, strings.Join(book.names(), ", "))
		}
		text, spread, overlap := spreadClause(protectNames(line.If))
		condition, err := book.condition(info, text)
		if err != nil {
			return nil, err
		}
		action := &proto.APLAction{Condition: condition, Action: &proto.APLAction_CastSpell{CastSpell: &proto.APLActionCastSpell{SpellId: info.protoID()}}}
		if spread > 1 && info.dot {
			action.Action = &proto.APLAction_Multidot{Multidot: &proto.APLActionMultidot{SpellId: info.protoID(), MaxDots: spread, MaxOverlap: constant(fmt.Sprintf("%gs", overlap))}}
		}
		rotation.PriorityList = append(rotation.PriorityList, &proto.APLListItem{Action: action})
	}
	return rotation, nil
}

// "spread=3" keeps a damage over time effect on three enemies, or a heal over
// time on three allies. Each target is checked on its own, so "missing" and
// "missing<3" apply to all of them.
func spreadClause(text string) (rest string, spread int32, overlap float64) {
	compact := func(part string) string { return strings.ReplaceAll(lowered(part), " ", "") }
	all := splitWords(text, "and")
	for _, part := range all {
		fmt.Sscanf(compact(part), "spread=%d", &spread)
	}
	if spread <= 1 {
		return text, 0, 0
	}
	parts := slices.DeleteFunc(all, func(part string) bool {
		part = compact(part)
		if part == "missing" || strings.HasPrefix(part, "spread=") {
			return true
		}
		n, err := fmt.Sscanf(part, "missing<%f", &overlap)
		return n == 1 && err == nil
	})
	return strings.Join(parts, " and "), spread, overlap
}

func lowered(text string) string { return strings.ToLower(strings.TrimSpace(text)) }

func (book *spellBook) names() []string {
	names := make([]string, 0, len(book.spells))
	for _, info := range book.spells {
		names = append(names, info.name)
	}
	slices.SortFunc(names, func(a, b string) int { return cmp.Compare(key(a), key(b)) })
	return names
}

var itemNames = map[int32]string{13444: "Major Mana Potion", 13442: "Mighty Rage Potion", 7676: "Thistle Tea", 33312: "Mana Gem"}

// Names of effects which are not abilities of the build maker.
var extraNames = map[int32]string{
	47964: "Firebolt", 47994: "Cleave", 54053: "Shadow Bite", 47992: "Lash of Pain", 32851: "Demonic Frenzy", 23720: "Blessing of the Black Book",
	20153: "Immolation", 19483: "Immolation", 11350: "Fire Shield", 12470: "Fire Nova", 13339: "Fire Blast",
	59637: "Fire Blast", 59638: "Frostbolt", 31707: "Waterbolt", 63619: "Shadowcrawl",
	12654: "Ignite", 32391: "Shadow Embrace", 20216: "Divine Favor", 31842: "Divine Illumination", 33697: "Blood Fury", 35706: "Master Demonologist",
	47283: "Empowered Imp", 53220: "Improved Steady Shot", 54153: "Judgements of the Pure", 54277: "Backdraft", 54741: "Firestarter", 57518: "Enrage",
	63244: "Pyroclasm", 69369: "Predator's Swiftness", 71165: "Molten Core", 200431: "Elune's Light", 200432: "Eureka!", 200435: "Rocket Barrage",
	59886: "Rake", 52474: "Bite", 52472: "Claw", 52476: "Smack", 61847: "Aspect of the Hawk", 58804: "Windfury Weapon", 64495: "Furious Howl", 50589: "Immolation Aura",
	58423: "Relentless Strikes", 51637: "Focused Attacks", 59072: "Improved Leader of the Pack", 67545: "Master of Elements",
	20272: "Illumination", 34953: "Go for the Throat",
	58790: "Flametongue Weapon", 1784: "Stealth",
}
