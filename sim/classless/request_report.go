package classless

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
)

// Report is the answer to a request.
type Report struct {
	Error string `json:"error,omitempty"`

	Goal   string  `json:"goal,omitempty"`
	DPS    Number  `json:"dps"`
	HPS    *Number `json:"hps,omitempty"`
	Threat *Number `json:"threat,omitempty"`
	Taken  *Number `json:"damageTaken,omitempty"`

	// Seconds without enough mana, per fight.
	OutOfMana float64 `json:"outOfManaSeconds"`
	Duration  float64 `json:"duration"`
	Targets   int     `json:"targets"`

	Abilities []ActionRow   `json:"damage"`
	Healing   []ActionRow   `json:"healing"`
	Buffs     []BuffRow     `json:"buffs"`
	Resources []ResourceRow `json:"resources"`

	Rotation []string           `json:"rotation"`
	CanUse   []string           `json:"abilitiesForRotation"`
	Setup    Setup              `json:"setup"`
	Gear     *Gear              `json:"gear,omitempty"`
	Stats    map[string]float64 `json:"stats"` // With the buffs of the fight.
	Sheet    map[string]float64 `json:"sheet"` // Without them, as the character sheet shows.
	Weights  []Weight           `json:"statWeights,omitempty"`
	Build    *Build             `json:"build,omitempty"`
	Link     string             `json:"link,omitempty"`
	Searched int                `json:"rotationsTried"`
	Warnings []string           `json:"warnings"`
	Log      string             `json:"log,omitempty"`
}

type Number struct {
	Average float64 `json:"average"`
	Spread  float64 `json:"spread"` // Standard deviation between fights.
	Min     float64 `json:"min"`
	Max     float64 `json:"max"`
	Error   float64 `json:"error"` // Margin of error of the average, 95%.
}

type ActionRow struct {
	Name    string  `json:"name"`
	Source  string  `json:"source"` // Player or the name of the pet.
	PerSec  float64 `json:"perSecond"`
	Share   float64 `json:"share"` // Percent.
	Casts   float64 `json:"casts"`
	Average float64 `json:"averageHit"`
	Crit    float64 `json:"crit"` // Percent of the hits.
	Miss    float64 `json:"miss"` // Percent avoided.
}

type BuffRow struct {
	Name   string  `json:"name"`
	Uptime float64 `json:"uptime"` // Percent.
	Target bool    `json:"onTarget,omitempty"`
}

type ResourceRow struct {
	Name   string  `json:"name"`
	Type   string  `json:"type"`
	PerSec float64 `json:"perSecond"`
}

type Weight struct {
	Stat  string  `json:"stat"`
	Value float64 `json:"value"` // Gained per point.
	Error float64 `json:"error"`
}

func round(value float64, digits int) float64 {
	scale := math.Pow(10, float64(digits))
	return math.Round(value*scale) / scale
}

func newNumber(metrics *proto.DistributionMetrics, iterations int32) Number {
	if math.IsNaN(metrics.Stdev) {
		metrics.Stdev = 0 // Every fight was the same, and the variance was rounded below zero.
	}
	return Number{Average: round(metrics.Avg, 1), Spread: round(metrics.Stdev, 1), Min: round(metrics.Min, 1), Max: round(metrics.Max, 1),
		Error: round(1.96*metrics.Stdev/max(1, math.Sqrt(float64(iterations))), 1)}
}

// RunJSON answers a JSON request with a JSON report.
func (simulator *Simulator) RunJSON(text []byte) []byte {
	var report *Report
	request := &Request{}
	if err := json.Unmarshal(text, request); err != nil {
		report = &Report{Error: "the request is not valid JSON: " + err.Error()}
	} else {
		report = simulator.Run(request)
	}
	result, err := json.Marshal(report)
	if err != nil {
		result, _ = json.Marshal(map[string]string{"error": err.Error()})
	}
	return result
}

// Run answers a request.
func (simulator *Simulator) Run(request *Request) (report *Report) {
	defer func() {
		if problem := recover(); problem != nil {
			report = &Report{Error: fmt.Sprint(problem)}
		}
	}()
	plan, err := NewPlan(request)
	if err != nil {
		return &Report{Error: err.Error()}
	}
	simulator.prepared = nil
	setup, lines, tried, err := simulator.Optimize(plan)
	if err != nil {
		return &Report{Error: err.Error()}
	}

	prepared := simulator.prepare(plan, &setup)
	if prepared.err != nil {
		return &Report{Error: prepared.err.Error()}
	}
	rotation, err := plan.customAPL()
	if err == nil && rotation == nil {
		rotation, err = prepared.book.rotation(lines)
	}
	if err != nil {
		return &Report{Error: err.Error()}
	}

	iterations := request.Iterations
	if iterations <= 0 {
		iterations = 500
	}
	iterations = min(iterations, 100000)
	simulator.report("Simulating", 0.92)
	raid := withRotation(prepared.raid, rotation)
	// A different seed than the search, so that the result is not biased by it.
	result := plan.run(raid, iterations, plan.seed()+1000003, request.Log)
	if result.ErrorResult != "" {
		message, _, _ := strings.Cut(result.ErrorResult, "\nStack Trace")
		return &Report{Error: message}
	}

	report = plan.report(raid, result, iterations)
	report.Setup, report.Gear, report.Searched = setup, prepared.gear, tried
	report.CanUse = prepared.book.names()
	for _, line := range lines {
		report.Rotation = append(report.Rotation, line.String())
	}
	if request.Log {
		report.Log = result.Logs
	}
	if request.StatWeights {
		simulator.report("Computing stat weights", 0.95)
		spread := report.DPS.Spread
		switch plan.goal {
		case "hps":
			spread = report.HPS.Spread
		case "tps":
			spread = report.Threat.Spread
		}
		report.Weights = simulator.weights(plan, setup, lines, spread, min(max(iterations, 1000), 3000))
	}
	return report
}

func (plan *Plan) report(raid *proto.Raid, result *proto.RaidSimResult, iterations int32) *Report {
	metrics := result.RaidMetrics
	player := metrics.Parties[0].Players[0]
	seconds := result.AvgIterationDuration
	total := float64(iterations) * seconds
	report := &Report{
		Goal: plan.goal, DPS: newNumber(metrics.Dps, iterations), Duration: round(seconds, 1), Targets: len(plan.encounter.Targets),
		Abilities: []ActionRow{}, Healing: []ActionRow{}, Buffs: []BuffRow{}, Resources: []ResourceRow{}, Rotation: []string{}, Warnings: []string{},
		OutOfMana: round(player.SecondsOomAvg, 1), Build: plan.Build, Link: plan.Build.Link(),
	}
	if metrics.Hps.Avg > 0 || plan.goal == "hps" {
		hps := newNumber(metrics.Hps, iterations)
		report.HPS = &hps
	}
	if plan.goal == "tps" {
		threat, taken := newNumber(player.Threat, iterations), newNumber(player.Dtps, iterations)
		report.Threat, report.Taken = &threat, &taken
	}

	effects := raid.Parties[0].Players[0].GetClassless().Options.ItemEffects
	nameOf := func(id core.ActionID) string {
		if id.SpellID >= itemEffectIDBase && int(id.SpellID-itemEffectIDBase) < len(effects) {
			return effects[id.SpellID-itemEffectIDBase].Name
		}
		return ActionName(id)
	}

	type rowKey struct{ source, name string }
	rows := map[rowKey]*[2]ActionRow{}
	addUnit := func(source string, unit *proto.UnitMetrics) {
		for _, action := range unit.Actions {
			id := rowKey{source, nameOf(core.ProtoToActionID(action.Id))}
			if rows[id] == nil {
				rows[id] = &[2]ActionRow{{Name: id.name, Source: source}, {Name: id.name, Source: source}}
			}
			for _, target := range action.Targets {
				landed := float64(target.Hits + target.Crits + target.Blocks + target.Glances)
				avoided := float64(target.Misses + target.Dodges + target.Parries)
				for i, amount := range []float64{target.Damage, target.Healing + target.Shielding} {
					if i == 1 && amount == 0 {
						continue
					}
					row := &rows[id][i]
					row.PerSec += amount / total
					row.Casts += float64(target.Casts) / float64(iterations)
					// Counts, turned into percentages below.
					row.Average += landed
					row.Crit += float64(target.Crits)
					row.Miss += avoided
				}
			}
		}
	}
	addUnit("Player", player)
	for _, pet := range player.Pets {
		addUnit(pet.Name, pet)
	}
	for _, pair := range rows {
		for i, whole := range []float64{metrics.Dps.Avg, metrics.Hps.Avg} {
			row := pair[i]
			if row.PerSec < 0.05 {
				continue
			}
			landed, avoided := row.Average, row.Miss
			row.Average, row.Miss = 0, 0
			if landed > 0 {
				row.Average = round(row.PerSec*total/landed, 0)
				row.Crit = round(100*row.Crit/landed, 1)
			}
			switch {
			case landed > 0:
				row.Miss = round(100*avoided/(landed+avoided), 1)
			case row.Casts > 0: // Only damage over time: show what one cast does.
				casts := row.Casts * float64(iterations)
				row.Average = round(row.PerSec*total/casts, 0)
				row.Miss = round(100*avoided/casts, 1)
			}
			row.Share = round(100*row.PerSec/max(whole, 1), 1)
			row.PerSec, row.Casts = round(row.PerSec, 1), round(row.Casts, 1)
			if i == 0 {
				report.Abilities = append(report.Abilities, row)
			} else {
				report.Healing = append(report.Healing, row)
			}
		}
	}
	for _, list := range [][]ActionRow{report.Abilities, report.Healing} {
		slices.SortFunc(list, func(a, b ActionRow) int { return cmp.Or(cmp.Compare(b.PerSec, a.PerSec), cmp.Compare(a.Name, b.Name)) })
	}

	addBuffs := func(unit *proto.UnitMetrics, onTarget bool) {
		for _, aura := range unit.Auras {
			uptime := round(100*aura.UptimeSecondsAvg/max(seconds, 1), 1)
			name := nameOf(core.ProtoToActionID(aura.Id))
			if uptime < 0.5 || strings.HasPrefix(name, "Spell ") {
				continue
			}
			report.Buffs = append(report.Buffs, BuffRow{Name: name, Uptime: min(uptime, 100), Target: onTarget})
		}
	}
	addBuffs(player, false)
	if len(result.EncounterMetrics.Targets) > 0 {
		addBuffs(result.EncounterMetrics.Targets[0], true)
	}
	slices.SortStableFunc(report.Buffs, func(a, b BuffRow) int { return cmp.Compare(b.Uptime, a.Uptime) })

	for _, resource := range player.Resources {
		perSec := round(resource.ActualGain/total, 2)
		if perSec == 0 || resource.Type == proto.ResourceType_ResourceTypeHealth {
			continue
		}
		report.Resources = append(report.Resources, ResourceRow{
			Name: nameOf(core.ProtoToActionID(resource.Id)), Type: strings.TrimPrefix(resource.Type.String(), "ResourceType"), PerSec: perSec,
		})
	}
	slices.SortStableFunc(report.Resources, func(a, b ResourceRow) int {
		return cmp.Or(cmp.Compare(a.Type, b.Type), cmp.Compare(b.PerSec, a.PerSec))
	})

	if sheet, err := computeStats(raid, plan.encounter); err == nil {
		report.Stats = sheetStats(stats.FromFloatArray(sheet.FinalStats.Stats))
		report.Sheet = sheetStats(stats.FromFloatArray(sheet.TalentsStats.Stats))
	}

	seen := map[string]bool{}
	for _, warning := range plan.Build.Warnings {
		if !seen[warning] {
			seen[warning] = true
			report.Warnings = append(report.Warnings, warning)
		}
	}
	plan.Build.Warnings = nil
	return report
}

// What the character sheet shows with every buff.
func sheetStats(values stats.Stats) map[string]float64 {
	return map[string]float64{
		"strength": round(values[stats.Strength], 0), "agility": round(values[stats.Agility], 0), "stamina": round(values[stats.Stamina], 0),
		"intellect": round(values[stats.Intellect], 0), "spirit": round(values[stats.Spirit], 0), "health": round(values[stats.Health], 0), "mana": round(values[stats.Mana], 0),
		"spellPower": round(values[stats.SpellPower], 0), "attackPower": round(values[stats.AttackPower], 0), "rangedAttackPower": round(values[stats.RangedAttackPower], 0),
		"meleeHit": round(values[stats.MeleeHit]/core.MeleeHitRatingPerHitChance, 2), "spellHit": round(values[stats.SpellHit]/core.SpellHitRatingPerHitChance, 2),
		"meleeCrit": round(values[stats.MeleeCrit]/core.CritRatingPerCritChance, 2), "spellCrit": round(values[stats.SpellCrit]/core.CritRatingPerCritChance, 2),
		"hasteRating": round(values[stats.SpellHaste], 0), "expertiseRating": round(values[stats.Expertise], 0), "armorPenetrationRating": round(values[stats.ArmorPenetration], 0),
		"mp5": round(values[stats.MP5], 0), "armor": round(values[stats.Armor], 0),
	}
}

// Value of each stat: what some more of it adds, divided by how much was added.
func (simulator *Simulator) weights(plan *Plan, setup Setup, lines []RotationLine, deviation float64, iterations int32) []Weight {
	const seed = 77
	jobs := []Job{{Setup: setup, Lines: lines, Iterations: iterations, Seed: seed}}
	for _, stat := range []struct {
		name   string
		amount float64
	}{
		{"strength", 40}, {"agility", 40}, {"stamina", 40}, {"intellect", 40}, {"spirit", 40}, {"spellPower", 40}, {"attackPower", 60}, {"hitRating", 16}, {"critRating", 42},
		{"hasteRating", 30}, {"expertiseRating", 10}, {"armorPenetrationRating", 40}, {"mp5", 20},
	} {
		jobs = append(jobs, Job{Setup: setup, Lines: lines, Iterations: iterations, Seed: seed, Stat: stat.name, Amount: stat.amount})
	}
	scores := simulator.evaluateJobs(plan, jobs)
	var weights []Weight
	for i, job := range jobs[1:] {
		weights = append(weights, Weight{Stat: job.Stat, Value: round((scores[i+1]-scores[0])/job.Amount, 2),
			Error: round(1.96*deviation*1.41/math.Sqrt(float64(iterations))/job.Amount, 2)})
	}
	slices.SortStableFunc(weights, func(a, b Weight) int { return cmp.Compare(b.Value, a.Value) })
	return weights
}
