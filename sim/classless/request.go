package classless

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
	"google.golang.org/protobuf/encoding/protojson"
)

// Request is the simple JSON format used by the page, the command line and AI assistants.
// Every field is optional except the build.
type Request struct {
	// Link of the Deus build maker. Abilities, talents, racials and glyphs below are added to it.
	Build     string         `json:"build"`
	Abilities []string       `json:"abilities"`
	Talents   map[string]int `json:"talents"`
	Racials   []string       `json:"racials"`
	Glyphs    []string       `json:"glyphs"`

	// What to maximise: "dps", "hps" or "tps" (threat).
	Goal  string `json:"goal"`
	Gear  Gear   `json:"gear"`
	Setup Setup  `json:"setup"`
	Fight Fight  `json:"fight"`
	Buffs Buffs  `json:"buffs"`

	Consumables []string `json:"consumables"`

	// Priority list, best first. Empty to let the simulator search for a good one.
	Rotation []RotationLine `json:"rotation"`
	// Advanced: a complete rotation in the WoWSims format, used instead of the priority list.
	APL json.RawMessage `json:"apl"`

	Iterations int32 `json:"iterations"`
	Seed       int64 `json:"seed"`
	// How long to search for a rotation: "quick", "normal" or "thorough".
	Search string `json:"search"`
	// Writes the combat log of the first fight.
	Log bool `json:"log"`
	// Also computes the value of each stat.
	StatWeights bool `json:"statWeights"`
}

// Setup holds the choices made before the fight. Empty values are picked by the simulator.
type Setup struct {
	Style        string   `json:"style"`        // melee, ranged, caster
	Form         string   `json:"form"`         // none, cat, bear, moonkin, shadowform
	Stance       string   `json:"stance"`       // none, battle, defensive, berserker
	Pet          string   `json:"pet"`          // none, imp, voidwalker, succubus, felhunter, felguard, or a hunter pet family
	PetTalents   []string `json:"petTalents"`   // Hunter pet talents, such as "Cobra Reflexes 2".
	WarlockArmor string   `json:"warlockArmor"` // none, fel, demon
	MageArmor    string   `json:"mageArmor"`    // none, mage, molten
	Seal         string   `json:"seal"`         // none, command, righteousness
	Aura         string   `json:"aura"`         // none, devotion, retribution
	Blessing     string   `json:"blessing"`     // none, kings, might, wisdom (only your own)
	Shield       string   `json:"shield"`       // none, water, lightning
	ImbueMH      string   `json:"imbueMH"`      // none, windfury, flametongue, frostbrand, instant, deadly, wound
	ImbueOH      string   `json:"imbueOH"`
	EarthTotem   string   `json:"earthTotem"` // none, strength, stoneskin
	AirTotem     string   `json:"airTotem"`   // none, windfury, wrath
	FireTotem    string   `json:"fireTotem"`  // none, searing, magma, wrath, flametongue
	WaterTotem   string   `json:"waterTotem"` // none, manaspring, healing

	Tank          bool    `json:"tank"`
	RighteousFury bool    `json:"righteousFury"`
	BaseMana      float64 `json:"baseMana"`
	APPerStrength float64 `json:"apPerStrength"`
	APPerAgility  float64 `json:"apPerAgility"`
	RAPPerAgility float64 `json:"rapPerAgility"`
	// Innate stats of a naked character, used with the "items" gear mode.
	BaseStats map[string]float64 `json:"baseStats"`
	// Milliseconds.
	Reaction          int32   `json:"reaction"`
	RapturesPerMinute float64 `json:"rapturesPerMinute"`
}

type Fight struct {
	Duration  float64 `json:"duration"`
	Variation float64 `json:"variation"`
	Targets   int     `json:"targets"`
	Level     int32   `json:"level"`
	Armor     float64 `json:"armor"`
	Type      string  `json:"type"` // beast, demon, dragonkin, elemental, giant, humanoid, mechanical, undead
	// Share of the fight spent below 20%, 25% and 35% health, in percent.
	Execute20 *float64 `json:"execute20"`
	Execute25 *float64 `json:"execute25"`
	Execute35 *float64 `json:"execute35"`
	// Only for tanks.
	BossDamage float64 `json:"bossDamage"`
	BossSpeed  float64 `json:"bossSpeed"`
	HealingHps float64 `json:"healingHps"`
	Resistance float64 `json:"resistance"`
}

// Buffs given by other players. Your own are always added.
type Buffs struct {
	// "solo" for none, "raid" for a full raid.
	Preset string `json:"preset"`
	// Changes to the preset, such as {"bloodlust": false, "battleShout": 2}.
	Set map[string]any `json:"set"`
}

// RotationLine is an ability with the condition to use it.
type RotationLine struct {
	Spell string `json:"spell"`
	If    string `json:"if,omitempty"`
}

// A line can also be written as "Corruption if missing".
func (line *RotationLine) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '"' {
		var text string
		if err := json.Unmarshal(data, &text); err != nil {
			return err
		}
		spell, condition, _ := strings.Cut(text, " if ")
		line.Spell, line.If = strings.TrimSpace(spell), strings.TrimSpace(condition)
		return nil
	}
	type plain RotationLine
	return json.Unmarshal(data, (*plain)(line))
}

func (line RotationLine) String() string {
	if line.If == "" {
		return line.Spell
	}
	return line.Spell + " if " + line.If
}

func ptr[T any](value T) *T { return &value }

// Plan is a request turned into everything the engine needs, plus the choices still open.
type Plan struct {
	Request *Request
	Build   *Build

	encounter *proto.Encounter
	goal      string
	owns      map[string]bool
}

func NewPlan(request *Request) (*Plan, error) {
	build := newBuild()
	if link := strings.TrimSpace(request.Build); link != "" {
		if err := build.addLink(link); err != nil {
			return nil, err
		}
	}
	for _, name := range request.Abilities {
		build.addByName(name, 0)
	}
	names := make([]string, 0, len(request.Talents))
	for name := range request.Talents {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if request.Talents[name] > 0 {
			build.addByName(name, int32(request.Talents[name]))
		}
	}
	for _, name := range request.Racials {
		build.addRacial(name)
	}
	for _, name := range request.Glyphs {
		build.addGlyph(name)
	}
	if len(build.Abilities)+len(build.Talents) == 0 {
		return nil, fmt.Errorf("the build is empty: give a Deus build link or a list of abilities and talents")
	}
	if build.AE > 60 || build.TE > 51 {
		build.warn("The build costs %g AE and %d TE, more than the 60 AE and 51 TE of a level 60 character", build.AE, build.TE)
	}
	build.warnUnsupported()

	plan := &Plan{Request: request, Build: build, owns: nameSet(build.ownedNames())}
	switch goal := key(request.Goal); goal {
	case "":
		plan.goal = "dps"
		if request.Setup.Tank {
			plan.goal = "tps"
		}
	case "dps", "hps", "tps":
		plan.goal = goal
	case "threat", "tank":
		plan.goal = "tps"
	case "heal", "healing":
		plan.goal = "hps"
	default:
		return nil, fmt.Errorf("unknown goal %q: use dps, hps or tps", request.Goal)
	}
	plan.encounter = request.Fight.encounter(request.Setup.Tank || plan.goal == "tps")
	return plan, nil
}

var mobTypes = map[string]proto.MobType{
	"beast": proto.MobType_MobTypeBeast, "demon": proto.MobType_MobTypeDemon, "dragonkin": proto.MobType_MobTypeDragonkin, "elemental": proto.MobType_MobTypeElemental,
	"giant": proto.MobType_MobTypeGiant, "humanoid": proto.MobType_MobTypeHumanoid, "mechanical": proto.MobType_MobTypeMechanical, "undead": proto.MobType_MobTypeUndead,
}

func (fight *Fight) encounter(tanked bool) *proto.Encounter {
	orDefault := func(value float64, def float64) float64 {
		if value <= 0 {
			return def
		}
		return value
	}
	share := func(value *float64, def float64) float64 {
		if value == nil {
			return def
		}
		return min(max(*value, 0), 100) / 100
	}
	duration := min(orDefault(fight.Duration, 300), 1800)
	encounter := &proto.Encounter{
		Duration:             duration,
		DurationVariation:    min(max(fight.Variation, 0), duration/2),
		ExecuteProportion_20: share(fight.Execute20, 0.2),
		ExecuteProportion_25: share(fight.Execute25, 0.25),
		ExecuteProportion_35: share(fight.Execute35, 0.35),
	}
	level := fight.Level
	if level == 0 {
		level = core.CharacterLevel + 3
	}
	level = min(max(level, core.CharacterLevel), core.CharacterLevel+3)
	armor := fight.Armor
	if armor == 0 {
		armor = 3731
	} else if armor < 0 {
		armor = 0
	}
	for i := 0; i < min(max(fight.Targets, 1), 20); i++ {
		values := stats.Stats{stats.Armor: armor, stats.AttackPower: 220, stats.BlockValue: 30, stats.Health: 1e7}
		for _, school := range []stats.Stat{stats.ArcaneResistance, stats.FireResistance, stats.FrostResistance, stats.NatureResistance, stats.ShadowResistance} {
			values[school] = fight.Resistance
		}
		target := &proto.Target{Level: level, MobType: mobTypes[key(fight.Type)], Stats: values.ToFloatArray(), TankIndex: -1}
		if tanked {
			target.TankIndex = 0
			target.MinBaseDamage = orDefault(fight.BossDamage, 1800)
			target.DamageSpread = 0.3
			target.SwingSpeed = orDefault(fight.BossSpeed, 2)
			target.ParryHaste = true
		}
		encounter.Targets = append(encounter.Targets, target)
	}
	return encounter
}

// Raid builds the simulation input for a given setup and rotation.
func (plan *Plan) raid(setup *Setup, rotation *proto.APLRotation) (*proto.Raid, *Gear, error) {
	gear, err := plan.resolveGear(setup)
	if err != nil {
		return nil, nil, err
	}
	options, err := plan.options(setup, gear)
	if err != nil {
		return nil, nil, err
	}
	buffs, err := plan.buffProtos(setup)
	if err != nil {
		return nil, nil, err
	}
	items, err := gear.items()
	if err != nil {
		return nil, nil, err
	}
	extra, err := plan.consumableStats()
	if err != nil {
		return nil, nil, err
	}

	player := &proto.Player{
		Name: "Player", Class: proto.Class_ClassClassless,
		TalentsString: core.NamedTalentsPrefix + plan.Build.talentsString(),
		Equipment:     items,
		Consumes:      &proto.Consumes{}, Buffs: buffs.individual, BonusStats: &proto.UnitStats{},
		Spec:               &proto.Player_Classless{Classless: &proto.Classless{Options: options}},
		Rotation:           rotation,
		ReactionTimeMs:     setup.Reaction,
		ChannelClipDelayMs: 50,
		InFrontOfTarget:    options.Tank,
		DistanceFromTarget: 5,
	}
	if setup.Style == "ranged" || setup.Style == "caster" {
		player.DistanceFromTarget = 25
	}
	if options.Tank && plan.Request.Fight.HealingHps > 0 {
		player.HealingModel = &proto.HealingModel{Hps: plan.Request.Fight.HealingHps, CadenceSeconds: 2}
	}

	bonus, err := plan.bonusStats(setup, gear, player)
	if err != nil {
		return nil, nil, err
	}
	player.BonusStats.Stats = bonus.Add(extra).ToFloatArray()

	raid := core.SinglePlayerRaidProto(player, buffs.party, buffs.raid, buffs.debuffs)
	if plan.goal == "hps" {
		raid.TargetDummies = 4
	}
	if options.Tank {
		raid.Tanks = []*proto.UnitReference{{Type: proto.UnitReference_Player, Index: 0}}
	}
	return raid, gear, nil
}

// Stats to add to a naked character to get the requested gear.
func (plan *Plan) bonusStats(setup *Setup, gear *Gear, player *proto.Player) (stats.Stats, error) {
	sheet := key(gear.Mode) == "sheet"
	given := normalStats(gear.Stats)
	if sheet && given["rangedattackpower"] != 0 && given["attackpower"] != 0 {
		// The sheet shows two separate numbers.
		given["meleeattackpower"] = given["attackpower"]
		delete(given, "attackpower")
	}
	if sheet {
		// What is left out is as low as without items.
		for name, value := range defaultBaseStats {
			if _, ok := given[name]; !ok && name != "health" {
				given[name] = value
			}
		}
	}
	wanted := statList(given, plan.Build.warn)
	if !sheet {
		base := map[string]float64{}
		for name, value := range defaultBaseStats {
			base[name] = value
		}
		for name, value := range setup.BaseStats {
			base[key(name)] = value
		}
		return wanted.Add(statList(base, plan.Build.warn)), nil
	}

	// The sheet already includes talents and conversions between stats: look for the bonus which gives these totals.
	// Ratings are what the items give, without talents, so they need no search.
	asked := map[stats.Stat]bool{}
	for name := range given {
		if percent, ok := percentNames[key(name)]; ok {
			asked[percent.stat] = true
		} else if !strings.HasSuffix(key(name), "rating") {
			for _, stat := range statNames[key(name)] {
				asked[stat] = true
			}
		}
	}
	bonus := stats.Stats{}
	for stat := range wanted {
		if !asked[stats.Stat(stat)] {
			bonus[stat] = wanted[stat]
		}
	}
	if given["health"] == 0 {
		bonus[stats.Health] += defaultBaseStats["health"]
	}
	rotation := player.Rotation
	player.Rotation = &proto.APLRotation{Type: proto.APLRotation_TypeAPL}
	defer func() { player.Rotation = rotation }()
	raid := core.SinglePlayerRaidProto(player, &proto.PartyBuffs{}, &proto.RaidBuffs{}, &proto.Debuffs{})
	for step := 0; step < 12; step++ {
		player.BonusStats.Stats = bonus.ToFloatArray()
		result, err := computeStats(raid, plan.encounter)
		if err != nil {
			return bonus, err
		}
		have := stats.FromFloatArray(result.TalentsStats.Stats)
		largest := 0.0
		for stat := range asked {
			diff := wanted[stat] - have[stat]
			bonus[stat] += diff
			largest = max(largest, math.Abs(diff))
		}
		if largest < 0.1 {
			break
		}
	}
	return bonus, nil
}

func computeStats(raid *proto.Raid, encounter *proto.Encounter) (result *proto.PlayerStats, err error) {
	defer func() {
		if problem := recover(); problem != nil {
			err = fmt.Errorf("%v", problem)
		}
	}()
	return core.ComputeStats(&proto.ComputeStatsRequest{Raid: raid, Encounter: encounter}).RaidStats.Parties[0].Players[0], nil
}

// Reads the advanced rotation, if there is one.
func (plan *Plan) customAPL() (*proto.APLRotation, error) {
	if len(plan.Request.APL) == 0 || string(plan.Request.APL) == "null" {
		return nil, nil
	}
	rotation := &proto.APLRotation{}
	if err := protojson.Unmarshal(plan.Request.APL, rotation); err != nil {
		return nil, fmt.Errorf("the advanced rotation is not valid: %w", err)
	}
	rotation.Type = proto.APLRotation_TypeAPL
	return rotation, nil
}
