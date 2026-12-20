package classless

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/wowsims/wotlk/sim/core"
)

//go:embed catalogue.json
var catalogueJSON []byte

// Catalogue lists everything a Deus character can learn.
type Catalogue struct {
	Version  any              `json:"version"`
	Trees    []CatalogueTree  `json:"trees"`
	Racials  []CatalogueTrait `json:"racials"`
	Glyphs   []CatalogueGlyph `json:"glyphs"`
	spells   map[int32]*catalogueEntry
	byName   map[string][]*catalogueEntry
	byField  map[string]*catalogueEntry
	racials  map[int32]string
	glyphs   map[int32]string
	racialBy map[string]string
	glyphBy  map[string]string
}

type CatalogueTree struct {
	Class   string             `json:"class"`
	Name    string             `json:"name"`
	Spells  []CatalogueSpell   `json:"spells"`
	Talents []*CatalogueTalent `json:"talents"`
}
type CatalogueSpell struct {
	ID   int32  `json:"id"`
	Name string `json:"name"`
	AE   int32  `json:"ae"`
}
type CatalogueTalent struct {
	Ranks []int32 `json:"ranks"`
	Name  string  `json:"name"`
	AE    int32   `json:"ae"`
	TE    int32   `json:"te"`
	Field string  `json:"field"`
	Row   any     `json:"row"`
	Col   any     `json:"col"`
}
type CatalogueTrait struct {
	ID       int32  `json:"id"`
	Name     string `json:"name"`
	Category int    `json:"category"`
}
type CatalogueGlyph struct {
	ID   int32  `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
	Desc string `json:"desc"`
}

type catalogueEntry struct {
	class  string
	name   string
	points int32 // Rank granted by this id.
	talent *CatalogueTalent
	spell  *CatalogueSpell
}

var GetCatalogue = sync.OnceValue(func() *Catalogue {
	c := &Catalogue{
		spells:   map[int32]*catalogueEntry{},
		byName:   map[string][]*catalogueEntry{},
		byField:  map[string]*catalogueEntry{},
		racials:  map[int32]string{},
		glyphs:   map[int32]string{},
		racialBy: map[string]string{},
		glyphBy:  map[string]string{},
	}
	if err := json.Unmarshal(catalogueJSON, c); err != nil {
		panic(err)
	}
	for t := range c.Trees {
		tree := &c.Trees[t]
		for i := range tree.Spells {
			spell := &tree.Spells[i]
			entry := &catalogueEntry{class: tree.Class, name: spell.Name, points: 1, spell: spell}
			c.spells[spell.ID] = entry
			c.byName[key(spell.Name)] = append(c.byName[key(spell.Name)], entry)
		}
		for _, talent := range tree.Talents {
			for rank, id := range talent.Ranks {
				c.spells[id] = &catalogueEntry{class: tree.Class, name: talent.Name, points: int32(rank + 1), talent: talent}
			}
			entry := c.spells[talent.Ranks[len(talent.Ranks)-1]]
			c.byName[key(talent.Name)] = append(c.byName[key(talent.Name)], entry)
			if talent.Field != "" {
				c.byField[talent.Field] = entry
			}
		}
	}
	for _, racial := range c.Racials {
		c.racials[racial.ID] = racial.Name
		c.racialBy[key(racial.Name)] = racial.Name
	}
	for _, glyph := range c.Glyphs {
		c.glyphs[glyph.ID] = glyph.Name
		c.glyphBy[key(glyph.Name)] = glyph.Name
		c.glyphBy[key(strings.TrimPrefix(glyph.Name, "Glyph of "))] = glyph.Name
	}
	return c
})

// Build is the set of things a character learned.
type Build struct {
	Abilities []string       `json:"abilities"`
	Talents   map[string]int `json:"talents"` // "Class: Talent" to points.
	Racials   []string       `json:"racials"`
	Glyphs    []string       `json:"glyphs"`
	AE        float64        `json:"ae"`
	TE        int            `json:"te"`
	Warnings  []string       `json:"warnings"`

	fields map[string]int32
	seen   map[string]bool
}

func newBuild() *Build {
	return &Build{Talents: map[string]int{}, fields: map[string]int32{}, seen: map[string]bool{}, Abilities: []string{}, Racials: []string{}, Glyphs: []string{}, Warnings: []string{}}
}

func (b *Build) warn(format string, args ...any) {
	b.Warnings = append(b.Warnings, fmt.Sprintf(format, args...))
}

func (b *Build) add(entry *catalogueEntry, points int32) {
	if entry.talent == nil {
		if !b.seen[entry.class+entry.name] {
			b.seen[entry.class+entry.name] = true
			b.Abilities = append(b.Abilities, entry.name)
			b.AE += float64(entry.spell.AE) / 2
		}
		return
	}
	talent := entry.talent
	points = min(points, int32(len(talent.Ranks)))
	if points <= 0 {
		return
	}
	name := entry.class + ": " + talent.Name
	if old := int32(b.Talents[name]); old < points {
		b.Talents[name] = int(points)
		b.AE += float64(talent.AE*(points-old)) / 2
		b.TE += int(talent.TE * (points - old))
	}
	if talent.Field != "" {
		b.fields[talent.Field] = max(b.fields[talent.Field], points)
	} else {
		b.warn("Talent not simulated: %s", name)
	}
}

// Adds an ability or a talent by name, such as "Fireball", "Ignite" or "Mage: Ignite".
func (b *Build) addByName(name string, points int32) {
	c := GetCatalogue()
	class, plain := "", name
	if cut := strings.IndexAny(name, ":."); cut > 0 && cut < 9 {
		class, plain = key(name[:cut]), name[cut+1:]
	}
	var found []*catalogueEntry
	for _, entry := range c.byName[key(plain)] {
		if class == "" || key(entry.class) == class {
			found = append(found, entry)
		}
	}
	if len(found) == 0 {
		// "Swipe" stands for "Swipe (Bear)" and "Swipe (Cat)".
		for _, form := range []string{" (Bear)", " (Cat)"} {
			found = append(found, c.byName[key(plain+form)]...)
		}
		if len(found) > 0 {
			for _, entry := range found {
				b.add(entry, max(points, entry.points))
			}
			return
		}
	}
	if len(found) == 0 {
		b.warn("Unknown ability or talent: %s", name)
		return
	}
	if len(found) > 1 && points > 0 {
		found = slices.DeleteFunc(found, func(entry *catalogueEntry) bool { return entry.talent == nil })
	}
	if len(found) > 1 && points <= 0 && slices.ContainsFunc(found, func(entry *catalogueEntry) bool { return entry.talent == nil }) {
		found = slices.DeleteFunc(found, func(entry *catalogueEntry) bool { return entry.talent != nil })
	}
	if len(found) > 1 {
		classes := map[string]bool{}
		for _, entry := range found {
			classes[entry.class] = true
		}
		if len(classes) > 1 {
			b.warn("%q exists in several classes, write it as \"%s: %s\". The first one was used", name, found[0].class, found[0].name)
		}
	}
	if len(found) > 0 {
		if points <= 0 {
			points = found[0].points
		}
		b.add(found[0], points)
	}
}

func (b *Build) addRacial(name string) {
	if full, ok := GetCatalogue().racialBy[key(name)]; ok {
		if !slices.Contains(b.Racials, full) {
			b.Racials = append(b.Racials, full)
		}
	} else {
		b.warn("Unknown racial: %s", name)
	}
}

func (b *Build) addGlyph(name string) {
	full, ok := GetCatalogue().glyphBy[key(name)]
	if !ok {
		b.warn("Unknown glyph: %s", name)
		return
	}
	if !slices.Contains(b.Glyphs, full) {
		b.Glyphs = append(b.Glyphs, full)
	}
}

// Adds everything in a link of the Deus build maker:
// b=<level>~<spell ids>~<racial ids>&g=<glyph ids>, with ids in base 36 joined by dots.
func (b *Build) addLink(link string) error {
	if cut := strings.IndexAny(link, "?#"); cut >= 0 {
		link = link[cut+1:]
	}
	c := GetCatalogue()
	ids := func(list string, add func(id int32)) error {
		for _, part := range strings.Split(list, ".") {
			if part == "" {
				continue
			}
			id, err := strconv.ParseInt(part, 36, 32)
			if err != nil {
				return fmt.Errorf("the build link contains an unreadable id: %q", part)
			}
			add(int32(id))
		}
		return nil
	}

	found := false
	for _, param := range strings.Split(link, "&") {
		name, value, _ := strings.Cut(param, "=")
		value = strings.NewReplacer("%7E", "~", "%7e", "~", "%2E", ".", "%2e", ".").Replace(value)
		var err error
		switch name {
		case "b":
			found = true
			parts := strings.Split(value, "~")
			if level, _ := strconv.Atoi(parts[0]); level != 60 {
				b.warn("The link is for level %s, the simulation is always at level 60", parts[0])
			}
			if len(parts) > 1 {
				err = ids(parts[1], func(id int32) {
					if entry, ok := c.spells[id]; ok {
						b.add(entry, entry.points)
					} else {
						b.warn("Unknown spell id in the link: %d", id)
					}
				})
			}
			if len(parts) > 2 && err == nil {
				err = ids(parts[2], func(id int32) {
					if racial, ok := c.racials[id]; ok {
						b.addRacial(racial)
					} else {
						b.warn("Unknown racial id in the link: %d", id)
					}
				})
			}
		case "g":
			err = ids(value, func(id int32) {
				if glyph, ok := c.glyphs[id]; ok {
					b.addGlyph(glyph)
				} else {
					b.warn("Unknown glyph id in the link: %d", id)
				}
			})
		}
		if err != nil {
			return err
		}
	}
	if !found {
		return fmt.Errorf("this is not a Deus build link: it has no \"b=\" part")
	}
	return nil
}

// Link of the Deus build maker for this build.
func (b *Build) Link() string {
	c := GetCatalogue()
	var spells, racials, glyphs []string
	b36 := func(id int32) string { return strconv.FormatInt(int64(id), 36) }
	for id, entry := range c.spells {
		if entry.talent != nil {
			if b.Talents[entry.class+": "+entry.name] == int(entry.points) {
				spells = append(spells, b36(id))
			}
		} else if b.seen[entry.class+entry.name] {
			spells = append(spells, b36(id))
		}
	}
	for id, name := range c.racials {
		if slices.Contains(b.Racials, name) {
			racials = append(racials, b36(id))
		}
	}
	for id, name := range c.glyphs {
		if slices.Contains(b.Glyphs, name) {
			glyphs = append(glyphs, b36(id))
		}
	}
	slices.Sort(spells)
	slices.Sort(racials)
	slices.Sort(glyphs)
	link := "https://deuswow.com/builds?b=60~" + strings.Join(spells, ".") + "~" + strings.Join(racials, ".")
	if len(glyphs) > 0 {
		link += "&g=" + strings.Join(glyphs, ".")
	}
	return link
}

// Abilities and talents together: many abilities are granted by talents.
func (b *Build) ownedNames() []string {
	names := slices.Clone(b.Abilities)
	for name := range b.Talents {
		_, plain, _ := strings.Cut(name, ": ")
		names = append(names, plain)
	}
	slices.Sort(names)
	return names
}

func (b *Build) talentsString() string {
	var parts []string
	for field, points := range b.fields {
		parts = append(parts, fmt.Sprintf("%s=%d", field, points))
	}
	slices.Sort(parts)
	return strings.Join(parts, ";")
}

// Abilities which do something for damage, healing or threat that is not simulated.
// Abilities and talents of a fight which the simulator leaves out, and why.
// What has no effect on damage, healing or threat (movement, crowd control,
// survival) is not listed.
var notSimulated = map[string]string{
	"Solar Beam": "no damage on its own", "Wyvern Sting": "its damage starts after the sleep", "Ravage": "needs stealth", "Pounce": "needs stealth",
	"Victory Rush": "needs a kill", "Deadly Throw": "", "Recuperate": "only heals the rogue", "Gouge": "it stops the attack", "Scatter Shot": "it stops the attack",
	"Soul Swap": "", "Drain Mana": "", "Mana Burn": "", "Snake Trap": "", "Mocking Blow": "", "Retaliation": "", "Inner Rage": "",
	"Earth Elemental Totem": "", "Seal of Justice": "", "Seal of Light": "", "Judgement of Justice": "", "Alter Time": "", "Diffuse Magic": "",
	"Improved Succubus": "", "Aura of Foreboding": "", "Dark Intent": "only the 3% haste counts, not the stacks given by the other player",
	"Living Seed": "", "Savage Defense": "",
}

var notSimulatedKeys = sync.OnceValue(func() map[string]string {
	keys := map[string]string{}
	for name, reason := range notSimulated {
		keys[key(name)] = reason
	}
	return keys
})

func (b *Build) warnUnsupported() {
	var list []string
	add := func(name string) {
		if reason, ok := notSimulatedKeys()[key(name)]; ok {
			list = append(list, name+core.Ternary(reason == "", "", " ("+reason+")"))
		}
	}
	for _, name := range b.Abilities {
		add(name)
	}
	talents := make([]string, 0, len(b.Talents))
	for name := range b.Talents {
		talents = append(talents, name[strings.Index(name, ":")+1:])
	}
	slices.Sort(talents)
	for _, name := range talents {
		add(strings.TrimSpace(name))
	}
	for _, name := range b.Glyphs {
		if !GlyphSupported(name) {
			list = append(list, name)
		}
	}
	if len(list) > 0 {
		b.warn("Not simulated: %s", strings.Join(list, ", "))
	}
}
