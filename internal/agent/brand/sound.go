package brand

import (
	"slices"
	"strings"
	"unicode"
)

const (
	markWordsMost  = 3
	bonesSure      = 3
	bonesForgiving = 4
	soundVowels    = "aeiouy"
	hushing        = "S"
	anyVowel       = "a"
	softenBefore   = "eiy"
)

var (
	cyrillicSounds = map[rune]string{
		'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d", 'е': "e", 'ё': "e", 'ж': "j", 'з': "s", 'и': "i", 'й': "i", 'к': "k", 'л': "l", 'м': "m",
		'н': "n", 'о': "o", 'п': "p", 'р': "r", 'с': "s", 'т': "t", 'у': "u", 'ф': "f", 'х': "h", 'ц': "s", 'ч': hushing, 'ш': hushing, 'щ': hushing,
		'ы': "i", 'э': "e", 'ю': "u", 'я': "a",
	}
	digitSounds = map[rune]string{
		'0': "zero", '1': "one", '2': "two", '3': "three", '4': "four", '5': "five", '6': "six", '7': "seven", '8': "eight", '9': "nine",
	}
	soundClasses = strings.NewReplacer("tch", hushing, "sch", hushing, "ch", hushing, "sh", hushing, "ph", "f", "kh", "h", "th", "t", "ck", "k",
		"qu", "kv", "ts", "s", "dj", "j", "x", "ks", "q", "k", "w", "v", "z", "s")
)

func sound(word string) string {
	var letters strings.Builder
	for _, r := range strings.ToLower(word) {
		switch {
		case cyrillicSounds[r] != "":
			letters.WriteString(cyrillicSounds[r])
		case digitSounds[r] != "":
			letters.WriteString(digitSounds[r])
		case r < unicode.MaxASCII && unicode.IsLetter(r):
			letters.WriteRune(r)
		}
	}
	heard := []rune(soundClasses.Replace(letters.String()))
	for i, r := range heard {
		if r != 'c' {
			continue
		}
		heard[i] = 'k'
		if i+1 < len(heard) && strings.ContainsRune(softenBefore, heard[i+1]) || spelledOut(heard) {
			heard[i] = 's'
		}
	}
	return string(slices.Compact(heard))
}

func spelledOut(heard []rune) bool {
	return !strings.ContainsAny(string(heard), soundVowels)
}

func bones(heard string) string {
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune(soundVowels, r) {
			return -1
		}
		return r
	}, heard)
}

func soundsSame(a, b string) bool {
	a, b = sound(a), sound(b)
	left, right := bones(a), bones(b)
	return left != "" && left == right && (len(left) >= bonesSure || vowelsBlurred(a) == vowelsBlurred(b))
}

func soundsClose(a, b string) bool {
	left, right := bones(sound(a)), bones(sound(b))
	return min(len(left), len(right)) >= bonesForgiving && left[0] == right[0] && edits([]rune(left), []rune(right)) <= 1
}

func vowelsBlurred(heard string) string {
	return string(slices.Compact([]rune(strings.Map(func(r rune) rune {
		if strings.ContainsRune(soundVowels, r) {
			return rune(anyVowel[0])
		}
		return r
	}, heard))))
}

func Written(mark, message string) string {
	marks, words := wordsOf(mark), wordsOf(message)
	if len(marks) == 0 {
		return ""
	}
	whole := strings.Join(marks, "")
	for i, alike := range []func(a, b string) bool{soundsSame, soundsClose} {
		sizes := []int{1, 2, markWordsMost}
		if i > 0 {
			sizes = append([]int{len(marks)}, sizes...)
		}
		for _, size := range sizes {
			for at := 0; at+size <= len(words); at++ {
				if window := words[at : at+size]; alike(whole, strings.Join(window, "")) {
					return strings.Join(window, " ")
				}
			}
		}
	}
	for _, own := range marks {
		if len(bones(sound(own))) < bonesSure {
			continue
		}
		for _, word := range words {
			if soundsSame(own, word) || soundsClose(own, word) {
				return word
			}
		}
	}
	return ""
}
