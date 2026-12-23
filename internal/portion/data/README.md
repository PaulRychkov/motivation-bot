# Portion engine data

Tab-separated tables embedded into the `portion` package. Every row of every table that carries a number has its source in the last column; rows that are computed or derived say so at the start of that column (`computed from`, `derived`, `DERIVED`). Nothing here is typed from memory: a value either quotes a published source, is computed from the USDA FNDDS table that the planner service ships, or is a stated geometric middle of such values.

## Files

`groups.tsv`: the food groups of the engine (id, Russian and English title, USDA families, the lowest and highest plausible kcal per gram, whether the group usually hides in a dish). The kcal band is the sanity check for every per-100 value: a value outside the band of its group is replaced. Bands are the minimum and maximum energy density of the FNDDS foods of the group's families.

`densities.tsv`: grams per millilitre for foods that people state in millilitres, spoons or glasses. Sources are FNDDS 2017-2018 portion rows (each row names the FNDDS food code and the portion it was computed from) and a few liquids from standard tables. Used to turn «300 мл» and «2 ложки» into grams.

`units.tsv`: household units in millilitres or grams: metric teaspoon (5 ml), dessert spoon (10 ml), tablespoon (15 ml), the faceted glass, the nutrition-labelling cup (240 ml, US FDA 21 CFR 101.9), a leaf, a clove and a sprig (FNDDS 2017-2018) and chicken egg categories (GOST 31654-2012, midpoints of the printed weight ranges).

`references.tsv`: objects of known size that can be seen in a photo and used for scale: bank card (ISO/IEC 7810 ID-1), A4 sheet (ISO 216), standard 12 fl oz can, circulation coins (Bank of Russia specifications) and typical plate diameters. The plate rows are typical ranges of retail sets: no standard exists, and the rows say so.

`portions.tsv`: usual portions in grams (low, middle, high) per dish and per group. Dish rows quote published weights: canteen menus of a university catering service (weeks of 22.04.2024, 16.09.2024 and 06.01.2025), typical menus for pupils published by regional authorities and a research institute of hygiene, diet-delivery and ready-food product pages (net weight printed on the page) and a few cafe menus. The middle is the most frequent printed weight; where only one weight is printed, low and high are derived as 0.71 and 1.45 of it from Kang et al., Nutrients 2019;11(7):1449, and the row says so. Four rows (chicken, turkey, meat, fish without a named dish) are the canteen weight of a main course. Group rows are DERIVED (median of the middles of the dish rows of the group) and say so. Context is `canteen`, `home` or `diet_delivery` and breaks ties when two rows match one name.

`canteen.tsv`: dishes of public canteens with a usual portion and the composition of 100 g. Every number is a median over published menus: first per document, then over documents, so one school with a long menu does not outweigh the others. The source column says how many menu lines and documents stand behind a row and lists them.

`cafe.tsv`: drinks, pastry, snacks and fast food as cafes sell them, from nutrition sheets printed by chains, menus with printed composition, FNDDS foods and, for a part of the rows, product pages of Open Food Facts. The unit column says what the weight belongs to: a portion, a cup, a piece, a slice, a spoon or a pack. Brand names are not kept: a named brand is looked up on the web by `internal/agent/brand`.

`ordinary.txt`: words of ordinary food and of talk about food. It carries no numbers. A word that is neither here nor in a name of any table may be a brand; a name made only of these words is never looked up on the web.

`pieces.tsv`: grams of one piece (an egg, a cutlet, a slice of bread, a cucumber, a sausage). The unit column tells a whole thing (`piece`) from a part of it (`slice`, `leaf`, `clove`, `sprig`, `ring`): a part is never counted as a whole portion. Sources are USDA FNDDS 2017-2018 portion weights (edible part as consumed, the `basis` column says `edible`), USDA FoodData Central SR Legacy, GOST 31654-2012 and 33394-2015, Rospotrebnadzor sampling norms and Nutrition Australia leaflets. Brand and crowd-sourced rows (Open Food Facts) were dropped on purpose.

`sizes.tsv`: size and count words as data: a factor of the usual portion («немного», «маленький», «большой», «пара») and number words. Factors come from Kang 2019 and Schlundt et al., Public Health Nutrition 2007;10(3):245-251 (small and large portion against medium), and from the National Cancer Institute Diet History Questionnaire coding page (medium is the reference portion). The «как вчера» row has no factor: it asks for the last recorded portion of the same dish.

`modifiers.tsv`: how words about composition move per-100 values. The fat and sugar factors are computed from pairs of the same FNDDS food listed with and without the property: 197 pairs «no added fat» against «fat added» (median fat ratio 0.377), 13 pairs baked against fried (1.43), 9 pairs reduced-fat against regular (1.4), 3 pairs unsweetened against sweetened (energy ratio 0.49). The energy factor scales the whole row and is 1 unless a pair of foods differs in everything, as instant noodles with and without the broth do. The rows for «пп», «диетический» and «немного сахара» are geometric middles between no change and the computed factor, and say so.

`profiles.tsv`: per group, the median per-100 value of every nutrient over the FNDDS foods of the group's families. Used to give an estimated dish micronutrients when no table food matches: the profile is scaled to the energy of the dish and the item is marked approximate.

## Known weak places

The canteen weights were read from published menu PDFs by a parser and checked by sampling, not row by row. The 0.71 and 1.45 spread is a literature default, not a measurement of that dish. Group portion rows, profile rows and the modifier rows for «пп» and «немного сахара» are derived. The drinks, sauces and other profiles are further than 20 % from their own Atwater energy; they are only used as a filler for micronutrients, never for energy.

## Licences

USDA FNDDS and FoodData Central SR Legacy are public domain (US Government works). GOST and Rospotrebnadzor documents, ISO specifications, menus and product pages are cited for facts (weights, dimensions) and are not redistributed. Research papers are cited for ratios. Single facts in `cafe.tsv` quote product pages of Open Food Facts (ODbL); the rows link to them.
