package core

import (
	"time"
)

// Deus is played at level 60, with the Wrath of the Lich King rules.
const CharacterLevel = 60

// Intellect for 1% spell critical strike chance.
const IntellectPerSpellCrit = 60.98

const GCDMin = time.Second * 1
const GCDDefault = time.Millisecond * 1500

const DefaultAttackPowerPerDPS = 14.0

// gtCombatRatings gives 4.6951 at level 60, the class scalar makes it 10% cheaper.
const ArmorPenPerPercentArmor = 4.6951 / 1.1

const MissDodgeParryBlockCritChancePerDefense = 0.04

const DefenseRatingToChanceReduction = (1.0 / DefenseRatingPerDefense) * MissDodgeParryBlockCritChancePerDefense / 100

const ResilienceRatingPerCritDamageReductionPercent = ResilienceRatingPerCritReductionChance / 2.2

// Updated based on formulas supplied by InDebt on WoWSims Discord
const EnemyAutoAttackAPCoefficient = 1.0 / (14.0 * 177.0)

const AverageMagicPartialResistMultiplier = 0.94

// IDs for items used in core
const (
	ItemIDAtieshMage            = 22589
	ItemIDAtieshWarlock         = 22630
	ItemIDBraidedEterniumChain  = 24114
	ItemIDChainOfTheTwilightOwl = 24121
	ItemIDEyeOfTheNight         = 24116
	ItemIDJadePendantOfBlasting = 20966
	ItemIDTheLightningCapacitor = 28785
)

type Hand bool

const MainHand Hand = true
const OffHand Hand = false
