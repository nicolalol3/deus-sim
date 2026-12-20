// Package classless combines every class into one character, as on the Deus server.
package classless

import (
	"strings"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
	"github.com/wowsims/wotlk/sim/druid"
	"github.com/wowsims/wotlk/sim/hunter"
	"github.com/wowsims/wotlk/sim/mage"
	"github.com/wowsims/wotlk/sim/paladin"
	"github.com/wowsims/wotlk/sim/priest"
	"github.com/wowsims/wotlk/sim/rogue"
	"github.com/wowsims/wotlk/sim/shaman"
	"github.com/wowsims/wotlk/sim/warlock"
	"github.com/wowsims/wotlk/sim/warrior"
	googleProto "google.golang.org/protobuf/proto"
)

func RegisterClassless() {
	core.RegisterAgentFactory(
		proto.Player_Classless{},
		proto.Spec_SpecClassless,
		func(character *core.Character, options *proto.Player) core.Agent {
			return NewClassless(character, options)
		},
		func(player *proto.Player, spec interface{}) {
			playerSpec, ok := spec.(*proto.Player_Classless)
			if !ok {
				panic("Invalid spec value for Classless!")
			}
			player.Spec = playerSpec
		},
	)
}

type Classless struct {
	*core.Character

	Options *proto.Classless_Options

	druid   *druid.Druid
	hunter  *hunter.Hunter
	mage    *mage.Mage
	paladin *paladin.Paladin
	priest  *priest.Priest
	rogue   *rogue.Rogue
	shaman  *shaman.Shaman
	warlock *warlock.Warlock
	warrior *warrior.Warrior

	classes []classAgent

	owned  map[string]bool
	racial map[string]bool
	glyphs map[string]bool

	// Points in each talent, as "mage.ignite".
	talents map[string]int32

	guldanAura   *core.Aura
	sealOfWisdom *core.Aura
}

type classAgent struct {
	name  string
	agent core.Agent
}

func (cl *Classless) GetCharacter() *core.Character { return cl.Character }
func (cl *Classless) GetDruid() *druid.Druid        { return cl.druid }
func (cl *Classless) GetHunter() *hunter.Hunter     { return cl.hunter }
func (cl *Classless) GetMage() *mage.Mage           { return cl.mage }
func (cl *Classless) GetPaladin() *paladin.Paladin  { return cl.paladin }
func (cl *Classless) GetPriest() *priest.Priest     { return cl.priest }
func (cl *Classless) GetRogue() *rogue.Rogue        { return cl.rogue }
func (cl *Classless) GetShaman() *shaman.Shaman     { return cl.shaman }
func (cl *Classless) GetWarlock() *warlock.Warlock  { return cl.warlock }
func (cl *Classless) GetWarrior() *warrior.Warrior  { return cl.warrior }

// Names are compared without case, spaces and punctuation.
func key(name string) string {
	var sb strings.Builder
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

func nameSet(names []string) map[string]bool {
	set := make(map[string]bool, len(names))
	for _, name := range names {
		set[key(name)] = true
	}
	return set
}

// Owns tells whether an ability or talent is part of the build.
func (cl *Classless) Owns(name string) bool { return cl.owned[key(name)] }

// HasRacial tells whether a racial trait is part of the build.
func (cl *Classless) HasRacial(name string) bool { return cl.racial[key(name)] }

// HasDeusGlyph tells whether a glyph is socketed, by name.
func (cl *Classless) HasDeusGlyph(name string) bool { return cl.glyphs[key(name)] }

// Spells whose name in the simulator differs from the Deus ability which grants them.
var spellGrantedBy = map[string][]string{
	"battlestance":             {"Stance Pack"},
	"defensivestance":          {"Stance Pack"},
	"berserkerstance":          {"Stance Pack"},
	"direbearform":             {"Bear Form"},
	"manglecat":                {"Mangle (Cat)", "Mangle"},
	"manglebear":               {"Mangle (Bear)", "Mangle"},
	"mangle":                   {"Mangle (Cat)", "Mangle (Bear)", "Mangle"},
	"swipe":                    {"Swipe (Cat)", "Swipe (Bear)"},
	"faeriefire":               {"Faerie Fire", "Faerie Fire (Feral)"},
	"aspectofthedragonhawk":    {"Aspect of the Hawk"},
	"judgementofcommand":       {"Judgement of Light", "Judgement of Wisdom", "Judgement of Justice"},
	"judgementofrighteousness": {"Judgement of Light", "Judgement of Wisdom", "Judgement of Justice"},
	"judgementofvengeance":     {"Judgement of Light", "Judgement of Wisdom", "Judgement of Justice"},
	"envenom":                  {"Envenom"},
	"immolationaura":           {"Metamorphosis"},
	"explosiveshot":            {"Explosive Shot"},
	"huntersmark":              {"Hunter's Mark"},
	"callofthewild":            {"Pet talents"},
	"rabid":                    {"Pet talents"},
	"roarofrecovery":           {"Pet talents"},
	"wolverinebite":            {"Pet talents"},
	"furioushowl":              {"Pet talents"},
	"savagerend":               {"Pet talents"},
}

// Abilities of other classes which work in Cat Form and Bear Form.
var usableShapeshifted = nameSet([]string{
	"Master's Call", "Rapid Fire", "Disengage", "Ice Block", "Hand of Freedom", "Divine Shield", "Divine Sacrifice",
	"Dispersion", "Slice and Dice", "Gouge", "Blade Flurry", "Shadowstep", "Shamanistic Rage", "Feral Spirit",
	"Tidal Force", "Burning Rush", "Soulshatter", "Thunder Clap", "Rallying Cry", "Berserker Rage", "Heroic Leap",
	"Death Wish", "Intervene", "Last Stand", "Shockwave",
})

func (cl *Classless) usableInForm(class string, ability string) bool {
	switch cl.startingForm() {
	case druid.Cat, druid.Bear:
		return class == "druid" || usableShapeshifted[ability] || strings.HasSuffix(ability, "totem")
	}
	return true
}

func (cl *Classless) ownsSpell(class string, actionID core.ActionID) bool {
	if actionID.SpellID == 0 {
		return false // Class items (thistle tea, mana gems) come from their own ability.
	}
	name, ok := spellNames[actionID.SpellID]
	if !ok {
		return false
	}
	k := key(name)
	if !cl.usableInForm(class, k) || k == "catform" || k == "direbearform" || k == "moonkinform" {
		return false // The form is chosen once, in the options.
	}
	if granted, ok := spellGrantedBy[k]; ok {
		for _, ability := range granted {
			if ability == "Pet talents" || cl.Owns(ability) {
				return true
			}
		}
		return false
	}
	return cl.owned[k]
}

// Runs class code, so that the engine knows whose spells are being registered.
func (cl *Classless) as(class string, fn func()) {
	cl.Classless.CurrentClass = class
	fn()
	cl.Classless.CurrentClass = ""
}

func NewClassless(character *core.Character, player *proto.Player) *Classless {
	options := player.GetClassless().GetOptions()
	if options == nil {
		options = &proto.Classless_Options{}
	}

	cl := &Classless{
		Character: character,
		Options:   options,
		owned:     nameSet(options.Abilities),
		racial:    nameSet(options.Racials),
		glyphs:    nameSet(options.Glyphs),
		talents:   parseTalents(player.TalentsString),
	}
	classTalents := classTalentsString(player.TalentsString)
	character.Classless = &core.ClasslessState{
		Agent:     cl,
		OwnsSpell: cl.ownsSpell,
		NotOwned:  make(map[core.ActionID]bool),
	}

	character.SetExtraGlyphs(cl.glyphIDs(options.Glyphs))

	cl.setupBaseStats()
	cl.setupResources()

	// Class constructors read their own spec options and talents from the player.
	withSpec := func(setSpec func(p *proto.Player)) *proto.Player {
		p := googleProto.Clone(player).(*proto.Player)
		p.TalentsString = classTalents
		setSpec(p)
		return p
	}

	cl.as("warrior", func() {
		cl.warrior = warrior.NewWarrior(character, classTalents, warrior.WarriorInputs{})
	})
	cl.as("rogue", func() {
		cl.rogue = rogue.NewRogue(character, withSpec(func(p *proto.Player) {
			p.Spec = &proto.Player_Rogue{Rogue: &proto.Rogue{Options: cl.rogueOptions()}}
		}))
	})
	cl.as("hunter", func() {
		cl.hunter = hunter.NewHunter(character, withSpec(func(p *proto.Player) {
			p.Spec = &proto.Player_Hunter{Hunter: &proto.Hunter{Options: cl.hunterOptions()}}
		}))
		if ranged := cl.GetRangedWeapon(); ranged != nil {
			cl.hunter.AmmoDPS = options.AmmoDps
			cl.hunter.AmmoDamageBonus = options.AmmoDps * ranged.SwingSpeed
			cl.hunter.NormalizedAmmoDamageBonus = options.AmmoDps * 2.8
		}
	})
	cl.as("paladin", func() {
		cl.paladin = paladin.NewPaladin(character, classTalents)
		cl.paladin.PaladinAura = options.Aura
	})
	cl.as("druid", func() {
		innervateTarget := &proto.UnitReference{}
		if cl.Owns("Innervate") {
			innervateTarget = &proto.UnitReference{Type: proto.UnitReference_Self}
		}
		cl.druid = druid.New(character, cl.startingForm(), druid.SelfBuffs{InnervateTarget: innervateTarget}, classTalents)
		cl.druid.ReplaceBearMHFunc = cl.druid.TryMaul
	})
	cl.as("shaman", func() {
		totems := options.Totems
		if totems == nil {
			totems = &proto.ShamanTotems{}
		}
		cl.shaman = shaman.NewShaman(character, classTalents, totems, shaman.SelfBuffs{
			Shield:  options.ShamanShield,
			ImbueMH: options.ImbueMh,
			ImbueOH: options.ImbueOh,
		}, true)
		cl.setupImbues()
	})
	cl.as("priest", func() {
		cl.priest = priest.New(character, priest.SelfBuffs{
			UseInnerFire:        options.InnerFire,
			UseShadowfiend:      cl.Owns("Shadowfiend"),
			PowerInfusionTarget: &proto.UnitReference{Type: proto.UnitReference_Self},
		}, classTalents)
		if options.Form != proto.Classless_Shadowform {
			cl.priest.Talents.Shadowform = false
		}
		cl.priest.Latency = float64(character.ChannelClipDelay.Milliseconds())
	})
	cl.as("mage", func() {
		cl.mage = mage.NewMage(character, withSpec(func(p *proto.Player) {
			p.Spec = &proto.Player_Mage{Mage: &proto.Mage{Options: cl.mageOptions()}}
		}))
	})
	cl.as("warlock", func() {
		cl.warlock = warlock.NewWarlock(character, withSpec(func(p *proto.Player) {
			p.Spec = &proto.Player_Warlock{Warlock: &proto.Warlock{Options: cl.warlockOptions()}}
		}))
		cl.setupDemonTalents()
	})

	cl.classes = []classAgent{
		{"warrior", cl.warrior},
		{"rogue", cl.rogue},
		{"hunter", cl.hunter},
		{"paladin", cl.paladin},
		{"druid", cl.druid},
		{"shaman", cl.shaman},
		{"priest", cl.priest},
		{"mage", cl.mage},
		{"warlock", cl.warlock},
	}
	return cl
}

func (cl *Classless) startingForm() druid.DruidForm {
	switch {
	case cl.Options.Form == proto.Classless_Cat && cl.Owns("Cat Form"):
		return druid.Cat
	case cl.Options.Form == proto.Classless_Bear && cl.Owns("Bear Form"):
		return druid.Bear
	case cl.Options.Form == proto.Classless_Moonkin && cl.Owns("Moonkin Form"):
		return druid.Moonkin
	}
	return druid.Humanoid
}

// Conversions between stats, which do not depend on the class here.
func (cl *Classless) setupBaseStats() {
	orDefault := func(value float64, def float64) float64 {
		if value == 0 {
			return def
		}
		return value
	}

	cl.SetClasslessBaseStats(orDefault(cl.Options.BaseMana, DefaultBaseMana))
	cl.AddStatDependency(stats.Strength, stats.AttackPower, orDefault(cl.Options.ApPerStrength, 2))
	cl.AddStatDependency(stats.Agility, stats.AttackPower, orDefault(cl.Options.ApPerAgility, 1))
	cl.AddStatDependency(stats.Agility, stats.RangedAttackPower, orDefault(cl.Options.RapPerAgility, 1))
	cl.AddStatDependency(stats.Agility, stats.MeleeCrit, core.CritRatingPerCritChance/AgilityPerCrit)
	cl.AddStatDependency(stats.Agility, stats.Dodge, core.DodgeRatingPerDodgeChance/AgilityPerDodge)
	cl.AddStatDependency(stats.Strength, stats.BlockValue, .5)
	cl.AddStatDependency(stats.BonusArmor, stats.Armor, 1)

	cl.PseudoStats.CanParry = true
	cl.PseudoStats.BaseDodge += 0.05
	cl.PseudoStats.BaseParry += 0.05
	if cl.Options.Tank {
		cl.PseudoStats.InFrontOfTarget = true
	}
}

// Mana, rage and energy are all usable at any time.
func (cl *Classless) setupResources() {
	cl.EnableManaBar()

	maxEnergy := 100.0
	if cl.Owns("Vigor") {
		maxEnergy += 10
	}
	if cl.HasDeusGlyph("Glyph of Vigor") {
		maxEnergy += 10
	}
	cl.EnableEnergyBar(maxEnergy)

	rage := core.RageBarOptions{
		RageMultiplier: core.TernaryFloat64(cl.Owns("Endless Rage"), 1.25, 1),
	}
	if mh := cl.GetMHWeapon(); mh != nil {
		rage.MHSwingSpeed = mh.SwingSpeed
	}
	if oh := cl.GetOHWeapon(); oh != nil {
		rage.OHSwingSpeed = oh.SwingSpeed
	}
	cl.EnableRageBar(rage)
	cl.SetCurrentPowerBar(core.ManaBar)

	melee := cl.Options.AttackStyle == proto.Classless_Melee
	ranged := cl.Options.AttackStyle == proto.Classless_Ranged && cl.HasRangedWeapon()
	cl.EnableAutoAttacks(cl, core.AutoAttackOptions{
		MainHand:        cl.WeaponFromMainHand(0), // Crit multipliers need the target, see Initialize.
		OffHand:         cl.WeaponFromOffHand(0),
		Ranged:          cl.WeaponFromRanged(0),
		AutoSwingMelee:  melee,
		AutoSwingRanged: ranged,
		ReplaceMHSwing:  cl.replaceMHSwing,
	})
}

// Next-melee attacks of several classes share the main hand swing.
func (cl *Classless) replaceMHSwing(sim *core.Simulation, mhSwingSpell *core.Spell) *core.Spell {
	if spell := cl.warrior.TryHSOrCleave(sim, mhSwingSpell); spell != mhSwingSpell {
		return spell
	}
	if cl.druid.InForm(druid.Bear) {
		return cl.druid.TryMaul(sim, mhSwingSpell)
	}
	// Raptor Strike replaces a swing whenever it is ready, while there is mana to spare.
	if raptor := cl.hunter.RaptorStrike; raptor != nil && cl.Owns("Raptor Strike") && cl.CurrentManaPercent() > 0.25 && raptor.CanCast(sim, cl.CurrentTarget) {
		return raptor
	}
	return mhSwingSpell
}

func (cl *Classless) setupImbues() {
	if !cl.HasMHWeapon() {
		cl.shaman.SelfBuffs.ImbueMH = proto.ShamanImbue_NoImbue
	}
	if !cl.HasOHWeapon() {
		cl.shaman.SelfBuffs.ImbueOH = proto.ShamanImbue_NoImbue
	}
	cl.shaman.ApplyFlametongueImbue(cl.imbueProcMask(proto.ShamanImbue_FlametongueWeapon), false)
	if cl.Owns("Feral Spirit") {
		cl.shaman.SpiritWolves = &shaman.SpiritWolves{
			SpiritWolf1: cl.shaman.NewSpiritWolf(1),
			SpiritWolf2: cl.shaman.NewSpiritWolf(2),
		}
	}
}

func (cl *Classless) imbueProcMask(imbue proto.ShamanImbue) core.ProcMask {
	var mask core.ProcMask
	if cl.shaman.SelfBuffs.ImbueMH == imbue {
		mask |= core.ProcMaskMeleeMH
	}
	if cl.shaman.SelfBuffs.ImbueOH == imbue {
		mask |= core.ProcMaskMeleeOH
	}
	return mask
}

func (cl *Classless) rogueOptions() *proto.Rogue_Options {
	if cl.Options.Rogue == nil || !cl.Owns("Poisons") {
		return &proto.Rogue_Options{}
	}
	return cl.Options.Rogue
}

func (cl *Classless) hunterOptions() *proto.Hunter_Options {
	options := &proto.Hunter_Options{}
	if cl.Options.Hunter != nil {
		options = googleProto.Clone(cl.Options.Hunter).(*proto.Hunter_Options)
	}
	options.UseHuntersMark = cl.Owns("Hunter's Mark")
	return options
}

func (cl *Classless) mageOptions() *proto.Mage_Options {
	if cl.Options.Mage == nil {
		return &proto.Mage_Options{}
	}
	return cl.Options.Mage
}

func (cl *Classless) warlockOptions() *proto.Warlock_Options {
	if cl.Options.Warlock == nil {
		return &proto.Warlock_Options{}
	}
	return cl.Options.Warlock
}

func (cl *Classless) AddRaidBuffs(raidBuffs *proto.RaidBuffs)    { cl.addOwnRaidBuffs(raidBuffs) }
func (cl *Classless) AddPartyBuffs(partyBuffs *proto.PartyBuffs) { cl.addOwnPartyBuffs(partyBuffs) }

func (cl *Classless) ApplyTalents() {
	cl.applySharedTalents()
	for _, class := range cl.classes {
		cl.as(class.name, class.agent.ApplyTalents)
	}
	cl.applyRacials()
	cl.applyDeusTalents()
	cl.applyGlyphs()
	cl.applyExtras()
	cl.registerItemEffects()
	if cl.Options.RapturesPerMinute > 0 {
		cl.priest.ApplyRapture(cl.Options.RapturesPerMinute)
	}
}

func (cl *Classless) Initialize() {
	cl.as("warrior", func() {
		cl.warrior.Initialize()
		cl.warrior.RegisterRecklessnessCD()
		cl.warrior.RegisterShatteringThrowCD()
		cl.warrior.RegisterShieldWallCD()
		if cl.PseudoStats.CanBlock {
			cl.warrior.RegisterShieldBlockCD()
		}
	})
	cl.as("rogue", cl.rogue.Initialize)
	cl.as("hunter", cl.hunter.Initialize)
	cl.as("paladin", func() {
		cl.paladin.Initialize()
		cl.paladin.RegisterAvengingWrathCD()
		if cl.Options.RighteousFury && cl.Owns("Righteous Fury") {
			cl.paladin.ActivateRighteousFury()
		}
	})
	cl.as("druid", func() {
		cl.druid.Initialize()
		cl.druid.RegisterAllSpells()
		if cl.Owns("Savage Defense") {
			cl.druid.RegisterSavageDefense()
		}
	})
	cl.as("shaman", func() {
		cl.shaman.Initialize()
		cl.shaman.RegisterFrostbrandImbue(cl.imbueProcMask(proto.ShamanImbue_FrostbrandWeapon))
		cl.shaman.RegisterFlametongueImbue(cl.imbueProcMask(proto.ShamanImbue_FlametongueWeapon), false)
		if cl.hasExtra("earthliving") && cl.Owns("Earthliving Weapon") && cl.HasMHWeapon() {
			cl.shaman.RegisterEarthlivingImbue(core.ProcMaskMeleeMH)
		}
		cl.shaman.RegisterWindfuryImbue(cl.imbueProcMask(proto.ShamanImbue_WindfuryWeapon))
		cl.shaman.RegisterHealingSpells()
	})
	cl.as("priest", func() {
		cl.priest.Initialize()
		cl.priest.RegisterHealingSpells()
		cl.priest.RegisterHolyFireSpell()
		cl.priest.RegisterSmiteSpell()
		cl.priest.RegisterPenanceSpell()
		cl.priest.RegisterHymnOfHopeCD()
	})
	cl.as("mage", cl.mage.Initialize)
	cl.as("warlock", cl.warlock.Initialize)

	cl.setupAutoAttackCrits()
	cl.registerDeusAbilities()
}

func (cl *Classless) Reset(sim *core.Simulation) {
	for _, class := range cl.classes {
		class.agent.Reset(sim)
	}

	cl.druid.EnterStartingForm(sim)

	if cl.Owns("Stance Pack") {
		switch cl.Options.Stance {
		case proto.Classless_Battle:
			cl.warrior.BattleStanceAura.Activate(sim)
			cl.warrior.Stance = warrior.BattleStance
		case proto.Classless_Defensive:
			cl.warrior.DefensiveStanceAura.Activate(sim)
			cl.warrior.Stance = warrior.DefensiveStance
		case proto.Classless_Berserker:
			cl.warrior.BerserkerStanceAura.Activate(sim)
			cl.warrior.Stance = warrior.BerserkerStance
		}
		cl.warrior.HomeStance = cl.warrior.Stance
	}

	if cl.sealOfWisdom != nil && cl.hasExtra("sealofwisdom") {
		cl.paladin.CurrentSeal = cl.sealOfWisdom
		cl.sealOfWisdom.Activate(sim)
	} else if cl.Options.UseSeal {
		switch cl.Options.Seal {
		case proto.PaladinSeal_Command:
			cl.paladin.CurrentSeal = cl.paladin.SealOfCommandAura
			cl.paladin.SealOfCommandAura.Activate(sim)
		case proto.PaladinSeal_Righteousness:
			cl.paladin.CurrentSeal = cl.paladin.SealOfRighteousnessAura
			cl.paladin.SealOfRighteousnessAura.Activate(sim)
		}
	}
	if cl.Options.RighteousFury && cl.Owns("Righteous Fury") {
		cl.paladin.RighteousFuryAura.Activate(sim)
	}
}

// White hits use every crit damage talent for weapons at once.
func (cl *Classless) setupAutoAttackCrits() {
	multiplier := cl.DefaultMeleeCritMultiplier() * (1 + 0.04*cl.t("rogue.prey_on_the_weak"))
	cl.AutoAttacks.MHConfig().CritMultiplier = multiplier
	cl.AutoAttacks.OHConfig().CritMultiplier = multiplier
	cl.AutoAttacks.RangedConfig().CritMultiplier = multiplier
}

func (cl *Classless) ExecuteCustomRotation(_ *core.Simulation) {}

func (cl *Classless) NewAPLValue(rot *core.APLRotation, config *proto.APLValue) core.APLValue {
	for _, class := range cl.classes {
		if value := class.agent.NewAPLValue(rot, config); value != nil {
			return value
		}
	}
	return nil
}

func (cl *Classless) NewAPLAction(rot *core.APLRotation, config *proto.APLAction) core.APLActionImpl {
	for _, class := range cl.classes {
		if action := class.agent.NewAPLAction(rot, config); action != nil {
			return action
		}
	}
	return nil
}
