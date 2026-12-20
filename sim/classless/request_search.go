package classless

import (
	"cmp"
	"encoding/json"
	"fmt"
	"runtime"
	"slices"
	"sync"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	googleProto "google.golang.org/protobuf/proto"
)

// Job is one short simulation of the search for the best rotation.
type Job struct {
	Setup      Setup          `json:"setup"`
	Lines      []RotationLine `json:"lines"`
	Iterations int32          `json:"iterations"`

	// For stat weights: a stat to add, and a seed other than the one of the search.
	Stat   string  `json:"stat,omitempty"`
	Amount float64 `json:"amount,omitempty"`
	Seed   int64   `json:"seed,omitempty"`

	score float64
}

// Simulator runs requests. The zero value is ready to use.
type Simulator struct {
	// Scores a group of jobs. The page replaces it to share them among web workers.
	Evaluate func(plan *Plan, jobs []Job) []float64
	// Told what is going on, with an estimate of the part already done.
	Progress func(message string, done float64)

	prepared map[string]*preparedSetup
	mutex    sync.Mutex
}

// preparedSetup keeps what does not depend on the rotation.
type preparedSetup struct {
	once sync.Once
	raid *proto.Raid
	gear *Gear
	book *spellBook
	err  error
}

func (simulator *Simulator) prepare(plan *Plan, setup *Setup) *preparedSetup {
	text, _ := json.Marshal(setup)
	simulator.mutex.Lock()
	if simulator.prepared == nil {
		simulator.prepared = map[string]*preparedSetup{}
	}
	entry := simulator.prepared[string(text)]
	if entry == nil {
		entry = &preparedSetup{}
		simulator.prepared[string(text)] = entry
	}
	simulator.mutex.Unlock()
	entry.once.Do(func() {
		if entry.raid, entry.gear, entry.err = plan.raid(setup, nil); entry.err == nil {
			entry.book, entry.err = plan.probe(entry.raid)
		}
	})
	return entry
}

func withRotation(raid *proto.Raid, rotation *proto.APLRotation) *proto.Raid {
	raid = googleProto.Clone(raid).(*proto.Raid)
	raid.Parties[0].Players[0].Rotation = rotation
	return raid
}

func (plan *Plan) run(raid *proto.Raid, iterations int32, seed int64, log bool) *proto.RaidSimResult {
	return core.RunSim(&proto.RaidSimRequest{
		Raid:       raid,
		Encounter:  googleProto.Clone(plan.encounter).(*proto.Encounter),
		SimOptions: &proto.SimOptions{Iterations: iterations, RandomSeed: seed, DebugFirstIteration: log},
	}, nil)
}

func (plan *Plan) score(result *proto.RaidSimResult) float64 {
	if result.ErrorResult != "" {
		return 0
	}
	switch plan.goal {
	case "hps":
		return result.RaidMetrics.Hps.Avg
	case "tps":
		player := result.RaidMetrics.Parties[0].Players[0]
		// Threat of pets does not help the tank.
		return player.Threat.Avg + 0.02*result.RaidMetrics.Dps.Avg
	}
	return result.RaidMetrics.Dps.Avg
}

// Score runs one job.
func (simulator *Simulator) Score(plan *Plan, job *Job) float64 {
	prepared := simulator.prepare(plan, &job.Setup)
	if prepared.err != nil {
		return 0
	}
	rotation, err := plan.customAPL()
	if err == nil && rotation == nil {
		rotation, err = prepared.book.rotation(job.Lines)
	}
	if err != nil {
		return 0
	}
	raid := withRotation(prepared.raid, rotation)
	for _, stat := range statNames[key(job.Stat)] {
		raid.Parties[0].Players[0].BonusStats.Stats[stat] += job.Amount
	}
	return plan.score(plan.run(raid, job.Iterations, plan.seed()+job.Seed, false))
}

func (plan *Plan) targets() int { return len(plan.encounter.Targets) }

func (plan *Plan) seed() int64 {
	if plan.Request.Seed != 0 {
		return plan.Request.Seed
	}
	return 1
}

func (simulator *Simulator) evaluateJobs(plan *Plan, jobs []Job) []float64 {
	if simulator.Evaluate != nil {
		return simulator.Evaluate(plan, jobs)
	}
	return simulator.evaluateLocally(plan, jobs)
}

func (simulator *Simulator) evaluateLocally(plan *Plan, jobs []Job) []float64 {
	scores := make([]float64, len(jobs))
	workers := min(runtime.GOMAXPROCS(0), len(jobs))
	if workers <= 1 {
		for i := range jobs {
			scores[i] = simulator.Score(plan, &jobs[i])
		}
		return scores
	}
	// Setups register their weapons in the item database, which must not happen while simulations read it.
	for i := range jobs {
		simulator.prepare(plan, &jobs[i].Setup)
	}
	next := make(chan int)
	var group sync.WaitGroup
	for w := 0; w < workers; w++ {
		group.Add(1)
		go func() {
			defer group.Done()
			for i := range next {
				scores[i] = simulator.Score(plan, &jobs[i])
			}
		}()
	}
	for i := range jobs {
		next <- i
	}
	close(next)
	group.Wait()
	return scores
}

// search looks for the priority list which scores best.
type search struct {
	simulator  *Simulator
	plan       *Plan
	setup      Setup
	book       *spellBook
	iterations int32

	lines []RotationLine
	score float64
	tried int
	seen  map[string]float64
	alone []candidate // What each line adds when nothing else is used.
}

func (s *search) evaluate(jobs []Job) []float64 {
	scores := make([]float64, len(jobs))
	var missing []Job
	var places []int
	var keys []string
	for i, job := range jobs {
		text, _ := json.Marshal(job)
		if score, ok := s.seen[string(text)]; ok {
			scores[i] = score
			continue
		}
		missing = append(missing, job)
		places = append(places, i)
		keys = append(keys, string(text))
	}
	if len(missing) == 0 {
		return scores
	}
	s.tried += len(missing)
	fresh := s.simulator.evaluateJobs(s.plan, missing)
	for i, score := range fresh {
		scores[places[i]] = score
		s.seen[keys[i]] = score
	}
	return scores
}

// Takes the best of several lists, if it beats the current one.
func (s *search) adopt(lists [][]RotationLine) bool {
	if len(lists) == 0 {
		return false
	}
	jobs := make([]Job, len(lists))
	for i, lines := range lists {
		jobs[i] = Job{Setup: s.setup, Lines: lines, Iterations: s.iterations}
	}
	best := -1
	for i, score := range s.evaluate(jobs) {
		if score > s.score*1.001+0.01 {
			best, s.score = i, score
		}
	}
	if best >= 0 {
		s.lines = lists[best]
	}
	return best >= 0
}

type candidate struct {
	line RotationLine
	gain float64
}

// Utility and defensive abilities which would only waste time of the search.
var neverUseful = nameSet([]string{"Tricks of the Trade", "Misdirection", "Feint", "Vanish", "Cat Form", "Bear Form", "Moonkin Form", "Shadowform",
	"Battle Stance", "Defensive Stance", "Berserker Stance", "Hand of Salvation", "Soulshatter", "Fade"})

// Conditions worth trying for an ability.
func (info *spellInfo) conditions(plan *Plan) []string {
	name := key(info.name)
	switch name {
	case "lifetap", "darkpact":
		return []string{"mana<15", "mana<40", "mana<70"}
	case "evocation", "aspectoftheviper", "manatidetotem", "hymnofhope", "innervate", "divineplea", "dispersion":
		if info.selfAura {
			return []string{"mana<20 and missing", "mana<50 and missing", "mana<80 and missing"}
		}
		return []string{"mana<20", "mana<50"}
	case "aspectofthehawk", "aspectofthedragonhawk":
		return []string{"mana>90 and missing"}
	}
	var list []string
	switch {
	case info.nextSwing:
		return []string{"rage>=20", "rage>=40", "rage>=60", "rage>=80"}
	case info.finisher && (info.dot || info.selfAura || info.targetAura):
		return []string{"missing and cp>=5", "missing and cp>=3", "missing and cp>=1", "missing<2 and cp>=4", "cp>=5"}
	case info.finisher:
		return []string{"cp>=5", "cp>=4", "cp>=3", "cp>=5 and energy>=65"}
	case info.dot || info.targetAura || info.selfAura:
		list = append(list, "missing")
		if info.castTime > 0 {
			list = append(list, "missing<3")
		}
		if info.offGCD {
			if info.cd > 0 {
				list = append(list, "always")
			}
			return list
		}
		list = append(list, "always")
	case info.offGCD && info.cd == 0:
		return nil
	default:
		list = append(list, "always")
	}
	if info.dot && info.helpful && plan.goal == "hps" {
		list = append(list, "missing and spread=3", "missing and spread=5")
	} else if info.dot && plan.targets() > 1 {
		list = append(list, fmt.Sprintf("missing and spread=%d", min(plan.targets(), 3)), fmt.Sprintf("missing and spread=%d", min(plan.targets(), 6)))
	}
	if info.castTime > 0 && !info.channeled {
		list = append(list, "instant")
	}
	if info.rage {
		list = append(list, "rage>=50")
	}
	if info.energy {
		list = append(list, "energy>=60")
	}
	if name == "drainsoul" {
		list = append(list, "execute25")
	}
	return list
}

func newLine(spell string, condition string) RotationLine {
	if condition == "always" {
		condition = ""
	}
	return RotationLine{Spell: spell, If: condition}
}

func (s *search) candidates() []*candidate {
	var list []*candidate
	for _, info := range s.book.spells {
		if neverUseful[key(info.name)] {
			continue
		}
		if key(info.name) == "hellfire" && s.plan.targets() < 3 {
			continue // It burns the caster as much as the target.
		}
		for _, condition := range info.conditions(s.plan) {
			list = append(list, &candidate{line: newLine(info.name, condition)})
		}
	}
	return list
}

func insertAt(lines []RotationLine, index int, line RotationLine) []RotationLine {
	return slices.Insert(slices.Clone(lines), index, line)
}

func (s *search) uses(line RotationLine) bool {
	count := 0
	for _, used := range s.lines {
		if used == line {
			return true
		}
		if used.Spell == line.Spell {
			count++
		}
	}
	return count >= 2
}

// Adds abilities one at a time, always the one which helps most.
func (s *search) grow(rounds int, group int) {
	candidates := s.candidates()
	try := func(list []*candidate, everywhere bool) bool {
		var jobs []Job
		var owner []int
		for i, candidate := range list {
			if s.uses(candidate.line) {
				continue
			}
			places := []int{len(s.lines), 0}
			if everywhere && len(s.lines) > 3 {
				places = append(places, len(s.lines)/2, len(s.lines)/4, len(s.lines)*3/4)
			}
			slices.Sort(places)
			for _, place := range slices.Compact(places) {
				jobs = append(jobs, Job{Setup: s.setup, Lines: insertAt(s.lines, place, candidate.line), Iterations: s.iterations})
				owner = append(owner, i)
			}
			candidate.gain = -1
		}
		best, start := -1, s.score
		for j, score := range s.evaluate(jobs) {
			list[owner[j]].gain = max(list[owner[j]].gain, score-start)
			if score > s.score*1.001+0.01 {
				best, s.score = j, score
			}
		}
		if best >= 0 {
			s.lines = jobs[best].Lines
		}
		return best >= 0
	}

	for round := 0; round < rounds; round++ {
		if round == 0 {
			found := try(candidates, false)
			s.alone = s.alone[:0]
			for _, candidate := range candidates {
				s.alone = append(s.alone, *candidate)
			}
			if !found {
				return
			}
		} else {
			top := candidates[:min(group, len(candidates))]
			if !try(top, true) && (len(top) == len(candidates) || !try(candidates[len(top):], false)) {
				return
			}
		}
		slices.SortStableFunc(candidates, func(a, b *candidate) int { return cmp.Compare(b.gain, a.gain) })
	}
}

// Adding one ability at a time misses what only works together, such as combo
// points and finishers. This builds whole lists the way a player would (buffs,
// damage over time, cooldowns, finishers, resources, main attack), one for each
// possible main attack, and improves the best of them.
func (s *search) template() {
	best := map[string]candidate{}
	for _, c := range s.alone {
		if old, ok := best[c.line.Spell]; !ok || c.gain > old.gain {
			best[c.line.Spell] = c
		}
	}
	var mains []candidate
	var buffs, dots, nukes, finishers, resources []RotationLine
	for _, info := range s.book.spells {
		c, ok := best[info.name]
		if !ok {
			continue
		}
		name := key(info.name)
		switch {
		case name == "lifetap" || name == "darkpact":
			resources = append(resources, newLine(info.name, "mana<15"))
		case name == "evocation" || name == "divineplea" || name == "innervate":
			resources = append(resources, newLine(info.name, "mana<40 and missing"))
		case info.finisher && info.selfAura:
			buffs = append(buffs, newLine(info.name, "missing<2 and cp>=1"))
		case info.finisher && (info.dot || info.targetAura):
			dots = append(dots, newLine(info.name, "missing and cp>=4"))
		case info.finisher:
			finishers = append(finishers, newLine(info.name, "cp>=5"))
		case info.nextSwing:
			finishers = append(finishers, newLine(info.name, "rage>=60"))
		case info.offGCD:
		case c.gain <= 0:
		case info.dot && !info.channeled:
			dots = append(dots, c.line)
		case info.cd > 0:
			nukes = append(nukes, c.line)
		case c.line.If == "":
			mains = append(mains, c)
		}
	}
	gain := func(line RotationLine) float64 { return best[line.Spell].gain }
	for _, list := range [][]RotationLine{dots, nukes, finishers} {
		slices.SortStableFunc(list, func(a, b RotationLine) int { return cmp.Compare(gain(b), gain(a)) })
	}
	slices.SortStableFunc(mains, func(a, b candidate) int { return cmp.Compare(b.gain, a.gain) })
	if len(mains) == 0 {
		mains = []candidate{{}}
	}

	var lists [][]RotationLine
	for _, main := range mains[:min(6, len(mains))] {
		var fill []RotationLine
		if main.line.Spell != "" {
			fill = []RotationLine{main.line}
		}
		cooldowns := []RotationLine{{Spell: CooldownsLine}}
		if len(finishers) > 1 {
			for _, finisher := range finishers {
				lists = append(lists, slices.Concat(cooldowns, buffs, dots, nukes, []RotationLine{finisher}, resources, fill))
			}
		}
		lists = append(lists,
			slices.Concat(cooldowns, buffs, dots, nukes, finishers, resources, fill),
			slices.Concat(cooldowns, buffs, nukes, dots, finishers, resources, fill),
			slices.Concat(cooldowns, buffs, dots, finishers, resources, fill),
			slices.Concat(cooldowns, buffs, nukes, finishers, resources, fill),
			slices.Concat(cooldowns, buffs, finishers, resources, fill))
	}
	if len(lists) == 0 {
		return
	}

	lines, score := s.lines, s.score
	s.lines, s.score = nil, 0
	s.adopt(lists)
	s.refine(1)
	s.grow(4, 10)
	if s.score <= score {
		s.lines, s.score = lines, score
	}
}

// Moves, changes and removes the lines of the list.
func (s *search) refine(passes int) {
	for pass := 0; pass < passes; pass++ {
		changed := false
		for i := 0; i < len(s.lines); i++ {
			line := s.lines[i]
			without := slices.Delete(slices.Clone(s.lines), i, i+1)
			lists := [][]RotationLine{without}
			for _, place := range []int{0, i - 2, i - 1, i + 1, i + 2, len(without)} {
				if place >= 0 && place <= len(without) && place != i {
					lists = append(lists, insertAt(without, place, line))
				}
			}
			if info := s.book.byName[key(line.Spell)]; info != nil {
				for _, condition := range info.conditions(s.plan) {
					if other := newLine(line.Spell, condition); other != line {
						lists = append(lists, insertAt(without, i, other))
					}
				}
			}
			changed = s.adopt(lists) || changed
		}
		if !changed {
			return
		}
	}
}

// A shorter list is easier to play: drops the lines which make no difference.
func (s *search) shorten() {
	const iterations = 40
	job := func(lines []RotationLine) Job { return Job{Setup: s.setup, Lines: lines, Iterations: iterations} }
	score := s.evaluate([]Job{job(s.lines)})[0]
	for len(s.lines) > 1 {
		jobs := make([]Job, len(s.lines))
		for i := range s.lines {
			jobs[i] = job(slices.Delete(slices.Clone(s.lines), i, i+1))
		}
		best := -1
		var needed []RotationLine
		for i, other := range s.evaluate(jobs) {
			if other < score*0.999 {
				needed = append(needed, s.lines[i])
			} else if best < 0 || other > jobs[best].score {
				best = i
			}
			jobs[i].score = other
		}
		if best < 0 {
			return
		}
		// All of them at once, when they are not needed in place of each other.
		if len(needed) > 0 && len(needed) < len(s.lines)-1 {
			if other := s.evaluate([]Job{job(needed)})[0]; other >= score*0.999 {
				s.lines, score = needed, max(score, other)
				continue
			}
		}
		s.lines, score = jobs[best].Lines, max(score, jobs[best].score)
	}
}

type setupField struct {
	value   *string
	options []string
}

// The open choices of a setup, with what the build allows.
func (plan *Plan) fields(setup *Setup) []setupField {
	asked, owns := &plan.Request.Setup, plan.owns
	var fields []setupField
	add := func(given string, value *string, options ...string) {
		var allowed []string
		for _, option := range options {
			if option != "" && !slices.Contains(allowed, option) {
				allowed = append(allowed, option)
			}
		}
		if given == "" && len(allowed) > 0 {
			fields = append(fields, setupField{value, append(allowed, "none")})
		}
	}
	owned := func(option string, names ...string) string {
		for _, name := range names {
			if owns[key(name)] {
				return option
			}
		}
		return ""
	}

	add(asked.Stance, &setup.Stance, owned("berserker", "Stance Pack"), owned("battle", "Stance Pack"), owned("defensive", "Stance Pack"))

	hunterPet := owned("cat", "Call Pet", "Tame Beast", "Beast Mastery")
	pets := []string{owned("felguard", "Summon Felguard"), owned("imp", "Summon Imp"), owned("felhunter", "Summon Felhunter"), owned("succubus", "Summon Succubus"), hunterPet}
	if hunterPet != "" {
		pets = append(pets, "wolf", "raptor", "windserpent")
	}
	add(asked.Pet, &setup.Pet, pets...)

	add(asked.WarlockArmor, &setup.WarlockArmor, owned("fel", "Fel Armor"), owned("demon", "Demon Armor"))
	add(asked.MageArmor, &setup.MageArmor, owned("molten", "Molten Armor"), owned("mage", "Mage Armor"))
	add(asked.Seal, &setup.Seal, owned("command", "Seal of Command"), owned("righteousness", "Seal of Righteousness"), owned("wisdom", "Seal of Wisdom"))
	add(asked.Aura, &setup.Aura, owned("retribution", "Retribution Aura"), owned("devotion", "Devotion Aura"))
	add(asked.Blessing, &setup.Blessing, owned("kings", "Blessing of Kings"), owned("might", "Blessing of Might"), owned("wisdom", "Blessing of Wisdom"))
	add(asked.Shield, &setup.Shield, owned("lightning", "Lightning Shield"), owned("water", "Water Shield"))

	imbues := []string{owned("windfury", "Windfury Weapon"), owned("flametongue", "Flametongue Weapon"), owned("frostbrand", "Frostbrand Weapon"),
		owned("instant", "Poisons"), owned("deadly", "Poisons"), owned("wound", "Poisons")}
	add(asked.ImbueMH, &setup.ImbueMH, append(slices.Clone(imbues), owned("firestone", "Create Firestone"), owned("spellstone", "Create Spellstone"), owned("earthliving", "Earthliving Weapon"), owned("rockbiter", "Rockbiter Weapon"))...)
	add(asked.ImbueOH, &setup.ImbueOH, imbues...)

	add(asked.EarthTotem, &setup.EarthTotem, owned("strength", "Strength of Earth Totem"), owned("stoneskin", "Stoneskin Totem"))
	add(asked.AirTotem, &setup.AirTotem, owned("windfury", "Windfury Totem"), owned("wrath", "Wrath of Air Totem"))
	add(asked.FireTotem, &setup.FireTotem, owned("wrath", "Totem of Wrath"), owned("searing", "Searing Totem"), owned("magma", "Magma Totem"), owned("flametongue", "Flametongue Totem"))
	add(asked.WaterTotem, &setup.WaterTotem, owned("manaspring", "Mana Spring Totem"), owned("healing", "Healing Stream Totem"))
	return fields
}

// A reasonable start for the open choices of a setup.
func (plan *Plan) firstChoices(setup *Setup) {
	caster := setup.Style == "caster"
	better := func(options []string, names ...string) string {
		for _, name := range names {
			if slices.Contains(options, name) {
				return name
			}
		}
		return options[0]
	}
	for _, field := range plan.fields(setup) {
		switch field.value {
		case &setup.Stance:
			switch {
			case plan.goal == "tps" || setup.Tank:
				*field.value = "defensive"
			case caster || setup.Form == "cat" || setup.Form == "bear":
				*field.value = "none"
			default:
				*field.value = "berserker"
			}
		case &setup.Shield:
			*field.value = better(field.options, core.Ternary(caster, "water", "lightning"))
		case &setup.Blessing:
			*field.value = better(field.options, core.Ternary(caster, "kings", "might"))
		case &setup.ImbueMH:
			*field.value = better(field.options, core.Ternary(caster, "flametongue", "windfury"), "instant", "spellstone")
		case &setup.ImbueOH:
			*field.value = better(field.options, "flametongue", "deadly")
		case &setup.AirTotem:
			*field.value = better(field.options, core.Ternary(caster, "wrath", "windfury"))
		default:
			*field.value = field.options[0]
		}
	}
}

var meleeAbilities = nameSet([]string{"Heroic Strike", "Mortal Strike", "Bloodthirst", "Whirlwind", "Slam", "Devastate", "Shield Slam", "Revenge", "Overpower", "Rend", "Execute", "Cleave", "Bladestorm",
	"Colossus Smash", "Sinister Strike", "Backstab", "Mutilate", "Eviscerate", "Envenom", "Rupture", "Hemorrhage", "Killing Spree", "Fan of Knives", "Ambush", "Garrote", "Shiv", "Ghostly Strike", "Riposte",
	"Crusader Strike", "Divine Storm", "Hammer of the Righteous", "Seal of Command", "Seal of Righteousness", "Stormstrike", "Lava Lash", "Windfury Weapon", "Raptor Strike", "Mongoose Bite",
	"Cat Form", "Bear Form", "Feral Spirit", "Blade Flurry", "Adrenaline Rush", "Slice and Dice"})
var rangedAbilities = nameSet([]string{"Auto Shot", "Steady Shot", "Aimed Shot", "Arcane Shot", "Multi-Shot", "Chimera Shot", "Explosive Shot", "Kill Shot", "Black Arrow", "Serpent Sting", "Scorpid Sting",
	"Silencing Shot", "Volley", "Trueshot Aura", "Rapid Fire"})

// Ways of fighting worth comparing.
func (plan *Plan) archetypes() []Setup {
	asked := plan.Request.Setup
	owns := plan.owns
	gear := &plan.Request.Gear
	count := func(set map[string]bool) int {
		n := 0
		for name := range set {
			if owns[name] {
				n++
			}
		}
		return n
	}

	var styleNames []string
	if asked.Style != "" {
		styleNames = []string{key(asked.Style)}
	} else {
		melee, ranged := count(meleeAbilities), count(rangedAbilities)
		if plan.givesGear() && gear.Preset == "" && gear.MainHand == nil {
			melee = 0
		}
		if plan.givesGear() && gear.Preset == "" && (gear.Ranged == nil || key(gear.Ranged.Type) == "wand") {
			ranged = 0
		}
		if plan.goal == "hps" {
			melee, ranged = 0, 0
		}
		if melee > 0 || plan.goal == "tps" {
			styleNames = append(styleNames, "melee")
		}
		if ranged > 0 {
			styleNames = append(styleNames, "ranged")
		}
		if plan.goal != "tps" {
			styleNames = append(styleNames, "caster")
		}
	}

	var list []Setup
	for _, style := range styleNames {
		formNames := []string{"none"}
		if asked.Form != "" {
			formNames = []string{key(asked.Form)}
		} else {
			if style == "melee" && owns["catform"] && plan.goal == "dps" {
				formNames = append(formNames, "cat")
			}
			if style == "melee" && owns["bearform"] && plan.goal != "hps" {
				formNames = append(formNames, "bear")
			}
			if style != "melee" && owns["moonkinform"] && plan.goal != "hps" {
				formNames = append(formNames, "moonkin")
			}
			if style != "melee" && owns["shadowform"] && plan.goal != "hps" {
				formNames = append(formNames, "shadowform")
			}
		}
		for _, form := range formNames {
			setup := asked
			setup.Style, setup.Form = style, form
			if plan.goal == "tps" {
				setup.RighteousFury = owns["righteousfury"]
			}
			plan.firstChoices(&setup)
			list = append(list, setup)
		}
	}
	return list
}

func (simulator *Simulator) report(message string, done float64) {
	if simulator.Progress != nil {
		simulator.Progress(message, done)
	}
}

func (s *search) name() string {
	if s.setup.Form != "" && s.setup.Form != "none" {
		return s.setup.Style + ", " + s.setup.Form
	}
	return s.setup.Style
}

// Tries the other values of every open choice, with the same rotation.
func (s *search) improveSetup() {
	for range 2 {
		changed := false
		for i := range s.plan.fields(&s.setup) {
			fields := s.plan.fields(&s.setup)
			current := *fields[i].value
			var jobs []Job
			for _, option := range fields[i].options {
				if option != current {
					*fields[i].value = option
					jobs = append(jobs, Job{Setup: s.setup, Lines: s.lines, Iterations: s.iterations})
				}
			}
			*fields[i].value = current
			best := -1
			for j, score := range s.evaluate(jobs) {
				if score > s.score*1.001+0.01 {
					best, s.score = j, score
				}
			}
			if best >= 0 {
				s.setup, changed = jobs[best].Setup, true
			}
		}
		if !changed {
			break
		}
	}
	s.book = s.simulator.prepare(s.plan, &s.setup).book
}

// Optimize picks the setup and the rotation, leaving alone what the request fixes.
func (simulator *Simulator) Optimize(plan *Plan) (Setup, []RotationLine, int, error) {
	effort := map[string]struct {
		iterations int32
		passes     int
	}{"quick": {4, 1}, "": {8, 2}, "normal": {8, 2}, "thorough": {24, 4}}
	level, ok := effort[key(plan.Request.Search)]
	if !ok {
		return Setup{}, nil, 0, fmt.Errorf("unknown search %q: use quick, normal or thorough", plan.Request.Search)
	}

	given := plan.Request.Rotation
	custom := len(plan.Request.APL) > 0 && string(plan.Request.APL) != "null"
	setups := plan.archetypes()
	tried := 0
	var searches []*search
	for i, setup := range setups {
		prepared := simulator.prepare(plan, &setup)
		if prepared.err != nil {
			return Setup{}, nil, 0, prepared.err
		}
		s := &search{simulator: simulator, plan: plan, setup: setup, book: prepared.book, iterations: 4, seen: map[string]float64{}}
		simulator.report("Trying "+s.name(), 0.05+0.35*float64(i)/float64(len(setups)))
		if len(given) > 0 {
			s.lines = given
			s.score = s.evaluate([]Job{{Setup: s.setup, Lines: s.lines, Iterations: level.iterations}})[0]
		} else if !custom {
			s.lines = []RotationLine{{Spell: CooldownsLine}}
			s.score = s.evaluate([]Job{{Setup: s.setup, Lines: s.lines, Iterations: s.iterations}})[0]
			s.grow(20, 10)
			s.template()
		}
		searches = append(searches, s)
	}
	slices.SortStableFunc(searches, func(a, b *search) int { return cmp.Compare(b.score, a.score) })
	best := searches[0]
	if custom {
		return best.setup, nil, 0, nil
	}
	if len(given) > 0 {
		if best.score == 0 {
			if _, err := best.book.rotation(given); err != nil {
				return Setup{}, nil, 0, err
			}
		}
		best.iterations = level.iterations
		simulator.report("Choosing buffs and pets", 0.5)
		best.improveSetup()
		return best.setup, given, best.tried, nil
	}

	best = nil
	finalists := searches[:min(2, len(searches))]
	for i, s := range finalists {
		if i > 0 && s.score < 0.85*searches[0].score {
			break
		}
		part := 0.4 + 0.5*float64(i)/float64(len(finalists))
		s.iterations = level.iterations
		s.score = s.evaluate([]Job{{Setup: s.setup, Lines: s.lines, Iterations: s.iterations}})[0]
		simulator.report("Choosing buffs and pets for "+s.name(), part)
		s.improveSetup()
		simulator.report("Improving the rotation of "+s.name(), part+0.1)
		s.refine(level.passes)
		s.grow(10, 10)
		s.improveSetup()
		s.refine(1)
		if best == nil || s.score > best.score {
			best = s
		}
	}
	simulator.report("Shortening the rotation", 0.9)
	best.shorten()
	for _, s := range searches {
		tried += s.tried
	}
	if len(best.lines) == 0 {
		best.lines = []RotationLine{{Spell: CooldownsLine}}
	}
	return best.setup, best.lines, tried, nil
}
