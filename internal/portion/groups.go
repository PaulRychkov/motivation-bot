package portion

import (
	_ "embed"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
)

type Group string

const (
	WholeGrains     Group = "whole_grains"
	RefinedGrains   Group = "refined_grains"
	Legumes         Group = "legumes"
	VegetablesLeafy Group = "vegetables_leafy"
	VegetablesOther Group = "vegetables_other"
	Fruit           Group = "fruit"
	Berries         Group = "berries"
	NutsSeeds       Group = "nuts_seeds"
	RedMeat         Group = "red_meat"
	ProcessedMeat   Group = "processed_meat"
	Poultry         Group = "poultry"
	Fish            Group = "fish"
	Eggs            Group = "eggs"
	Dairy           Group = "dairy"
	Cheese          Group = "cheese"
	Oils            Group = "oils"
	Sweets          Group = "sweets"
	Drinks          Group = "drinks"
	Sauces          Group = "sauces"
	ReadyDishes     Group = "ready_dishes"
	OtherFood       Group = "other"
)

type GroupInfo struct {
	ID            Group
	Title         string
	English       string
	Families      []string
	KcalPerGram   [2]float64
	HiddenCarrier bool
}

type Processing int

const (
	ProcessingUnknown Processing = iota
	Unprocessed
	CulinaryIngredient
	Processed
	UltraProcessed
)

var processingTitles = map[Processing]string{
	ProcessingUnknown:  "не определено",
	Unprocessed:        "цельный продукт",
	CulinaryIngredient: "кулинарный ингредиент",
	Processed:          "обработанный",
	UltraProcessed:     "ультрапереработанный",
}

func (p Processing) Title() string { return processingTitles[p] }

func (p Processing) Valid() bool { return p >= ProcessingUnknown && p <= UltraProcessed }

type State string

const (
	StateUnknown   State = "unknown"
	StateRaw       State = "raw"
	StateDry       State = "dry"
	StateBoiled    State = "boiled"
	StateSteamed   State = "steamed"
	StateStewed    State = "stewed"
	StateFried     State = "fried"
	StateDeepFried State = "deep_fried"
	StateBaked     State = "baked"
	StateGrilled   State = "grilled"
	StateCanned    State = "canned"
	StateCured     State = "cured"
)

var allStates = []State{StateUnknown, StateRaw, StateDry, StateBoiled, StateSteamed, StateStewed, StateFried, StateDeepFried, StateBaked, StateGrilled, StateCanned, StateCured}

var stateTitles = map[State]string{
	StateUnknown: "не определено", StateRaw: "сырое", StateDry: "сухое", StateBoiled: "варёное", StateSteamed: "на пару",
	StateStewed: "тушёное", StateFried: "жареное", StateDeepFried: "во фритюре", StateBaked: "запечённое", StateGrilled: "на гриле",
	StateCanned: "консервированное", StateCured: "копчёное или солёное",
}

func (s State) Title() string { return stateTitles[s] }

func States() []State {
	out := make([]State, 0, len(allStates))
	for _, s := range allStates {
		if s != StateUnknown {
			out = append(out, s)
		}
	}
	return out
}

var stateFamilies = map[State]string{
	StateBoiled: "wet", StateSteamed: "wet", StateStewed: "wet",
	StateBaked: "dry_heat", StateGrilled: "dry_heat",
	StateFried: "fat", StateDeepFried: "fat",
	StateRaw: "raw", StateDry: "dry", StateCanned: "canned", StateCured: "cured",
}

func (s State) Cooked() bool {
	switch s {
	case StateBoiled, StateSteamed, StateStewed, StateFried, StateDeepFried, StateBaked, StateGrilled:
		return true
	}
	return false
}

func (s State) AddsFat() bool { return s == StateFried || s == StateDeepFried }

var foodNameStates = map[string]State{
	"raw": StateRaw, "dried": StateDry, "dehydrated": StateDry, "canned": StateCanned,
	"fried": StateFried, "boiled": StateBoiled, "steamed": StateSteamed, "stewed": StateStewed, "braised": StateStewed,
	"baked": StateBaked, "roasted": StateBaked, "grilled": StateGrilled, "broiled": StateGrilled, "smoked": StateCured,
}

const participleEnding = `(?:ый|ий|ой|ая|ое|ые|ого|ую|ых|ым)$`

var spokenStates = []struct {
	said  *regexp.Regexp
	state State
}{
	{regexp.MustCompile(`^(?:фри|фритюр\p{L}*)$`), StateDeepFried},
	{regexp.MustCompile(`^(?:об|под|за|про)?жар[её]н+` + participleEnding), StateFried},
	{regexp.MustCompile(`^(?:(?:от|с)?вар[её]н+|отварн)` + participleEnding), StateBoiled},
	{regexp.MustCompile(`^(?:за|вы|ис)?печ[её]н+` + participleEnding), StateBaked},
	{regexp.MustCompile(`^(?:по)?туш[её]н+` + participleEnding), StateStewed},
	{regexp.MustCompile(`^гриль$`), StateGrilled},
	{regexp.MustCompile(`^копч[её]н+` + participleEnding), StateCured},
	{regexp.MustCompile(`^сыр` + participleEnding), StateRaw},
}

func StateNamed(name string) State {
	for _, word := range words(name) {
		for _, spoken := range spokenStates {
			if spoken.said.MatchString(word) {
				return spoken.state
			}
		}
	}
	return StateUnknown
}

func (s State) Fits(foodName string) bool {
	if s == StateUnknown {
		return true
	}
	var named []State
	cooked, uncooked := false, false
	for _, w := range words(foodName) {
		switch w {
		case "cooked":
			cooked = true
		case "uncooked":
			uncooked = true
		default:
			if st, ok := foodNameStates[w]; ok {
				named = append(named, st)
			}
		}
	}
	switch {
	case len(named) > 0:
		return slices.ContainsFunc(named, s.Compatible)
	case cooked:
		return s.Cooked()
	case uncooked:
		return s == StateRaw || s == StateDry
	}
	return true
}

func (s State) Compatible(other State) bool {
	if s == other || s == StateUnknown || other == StateUnknown {
		return true
	}
	return stateFamilies[s] != "" && stateFamilies[s] == stateFamilies[other]
}

var (
	//go:embed data/groups.tsv
	groupsData string
	//go:embed data/densities.tsv
	densitiesData string
	//go:embed data/units.tsv
	unitsData string
	//go:embed data/references.tsv
	referencesData string
)

type Tables struct {
	Groups     []GroupInfo
	Densities  []DensityRow
	Units      []UnitRow
	References []ReferenceRow
	Dishes     []DishRow
	Powders    []PowderRow
	byGroup    map[Group]GroupInfo
	words      *wordTables
	vocabulary vocabulary
}

var loadTables = sync.OnceValues(readTables)

func DefaultTables() (*Tables, error) { return loadTables() }

func readTables() (*Tables, error) {
	t := &Tables{byGroup: map[Group]GroupInfo{}}
	if err := t.readGroups(groupsData); err != nil {
		return nil, fmt.Errorf("groups.tsv: %w", err)
	}
	if err := t.readDensities(densitiesData); err != nil {
		return nil, fmt.Errorf("densities.tsv: %w", err)
	}
	if err := t.readUnits(unitsData); err != nil {
		return nil, fmt.Errorf("units.tsv: %w", err)
	}
	if err := t.readReferences(referencesData); err != nil {
		return nil, fmt.Errorf("references.tsv: %w", err)
	}
	if err := t.readWords(); err != nil {
		return nil, err
	}
	if err := t.readDishes(canteenData, true); err != nil {
		return nil, fmt.Errorf("canteen.tsv: %w", err)
	}
	if err := t.readDishes(cafeData, false); err != nil {
		return nil, fmt.Errorf("cafe.tsv: %w", err)
	}
	if err := t.readPowders(powdersData); err != nil {
		return nil, fmt.Errorf("powders.tsv: %w", err)
	}
	t.readVocabulary()
	return t, nil
}

func (t *Tables) readGroups(text string) error {
	rows, err := parseTable(text)
	if err != nil {
		return err
	}
	for _, r := range rows {
		low, err := r.number("kcal_g_low")
		if err != nil {
			return err
		}
		high, err := r.number("kcal_g_high")
		if err != nil {
			return err
		}
		g := GroupInfo{
			ID: Group(r["id"]), Title: r["title_ru"], English: r["title_en"], KcalPerGram: [2]float64{low, high},
			HiddenCarrier: r["hidden_carrier"] == "yes",
		}
		if r["families"] != "" {
			g.Families = strings.Split(r["families"], ",")
		}
		t.Groups = append(t.Groups, g)
		t.byGroup[g.ID] = g
	}
	return nil
}

func (t *Tables) Group(id Group) (GroupInfo, bool) {
	g, ok := t.byGroup[id]
	return g, ok
}

func (t *Tables) GroupIDs() []Group {
	out := make([]Group, len(t.Groups))
	for i, g := range t.Groups {
		out[i] = g.ID
	}
	return out
}

var groupAliases = map[string]Group{
	"whole_grain": WholeGrains, "whole grains": WholeGrains, "wholegrains": WholeGrains, "whole_grain_starch": WholeGrains, "цельные злаки": WholeGrains,
	"refined_starch": RefinedGrains, "refined_grain": RefinedGrains, "refined grains": RefinedGrains, "grains": RefinedGrains, "grain": RefinedGrains,
	"legume": Legumes, "beans": Legumes, "бобовые": Legumes,
	"vegetables_leafy": VegetablesLeafy, "leafy": VegetablesLeafy, "leafy_vegetables": VegetablesLeafy, "greens": VegetablesLeafy,
	"vegetables": VegetablesOther, "vegetable": VegetablesOther, "veg": VegetablesOther, "potato_roots": VegetablesOther, "овощи": VegetablesOther,
	"fruits": Fruit, "фрукты": Fruit, "berry": Berries, "ягоды": Berries,
	"nuts": NutsSeeds, "seeds": NutsSeeds, "nuts_seeds": NutsSeeds, "nuts and seeds": NutsSeeds,
	"meat": RedMeat, "beef": RedMeat, "pork": RedMeat, "lean_protein": RedMeat, "fatty_protein": RedMeat, "red meat": RedMeat,
	"processed meat": ProcessedMeat, "sausage": ProcessedMeat, "sausages": ProcessedMeat,
	"chicken": Poultry, "turkey": Poultry, "seafood": Fish, "egg": Eggs,
	"milk": Dairy, "dairy_products": Dairy, "oil": Oils, "fat": Oils, "added_fat": Oils, "fats": Oils,
	"sweet": Sweets, "desserts": Sweets, "sweets_desserts": Sweets, "dessert": Sweets, "sugar": Sweets,
	"drink": Drinks, "beverages": Drinks, "sugary_drinks": Drinks, "alcohol": Drinks, "sauce": Sauces,
	"mixed_dish": ReadyDishes, "mixed": ReadyDishes, "dish": ReadyDishes, "ready dishes": ReadyDishes, "ready_dish": ReadyDishes,
}

func (t *Tables) ParseGroup(text string) Group {
	key := strings.ToLower(strings.TrimSpace(text))
	if _, ok := t.byGroup[Group(key)]; ok {
		return Group(key)
	}
	if g, ok := groupAliases[key]; ok {
		return g
	}
	return OtherFood
}

var stateAliases = map[string]State{
	"cooked": StateBoiled, "boil": StateBoiled, "boiled": StateBoiled, "варёное": StateBoiled, "вареное": StateBoiled, "варёный": StateBoiled,
	"steam": StateSteamed, "steamed": StateSteamed, "stew": StateStewed, "braised": StateStewed, "tushenoe": StateStewed,
	"fry": StateFried, "pan_fried": StateFried, "sauteed": StateFried, "fried": StateFried, "жареное": StateFried,
	"deep fried": StateDeepFried, "deep-fried": StateDeepFried, "deepfried": StateDeepFried, "fried_deep": StateDeepFried,
	"bake": StateBaked, "roasted": StateBaked, "roast": StateBaked, "baked": StateBaked,
	"grill": StateGrilled, "broiled": StateGrilled, "bbq": StateGrilled,
	"fresh": StateRaw, "uncooked": StateRaw, "raw": StateRaw, "сырое": StateRaw,
	"dried": StateDry, "dry": StateDry, "сухое": StateDry,
	"can": StateCanned, "tinned": StateCanned, "smoked": StateCured, "salted": StateCured, "pickled": StateCured, "cured": StateCured,
	"ready": StateUnknown, "unknown": StateUnknown, "": StateUnknown, "none": StateUnknown, "n/a": StateUnknown,
}

func ParseState(text string) State {
	key := strings.ToLower(strings.TrimSpace(text))
	for _, s := range allStates {
		if string(s) == key {
			return s
		}
	}
	if s, ok := stateAliases[key]; ok {
		return s
	}
	return StateUnknown
}
