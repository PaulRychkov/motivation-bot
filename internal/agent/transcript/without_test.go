package transcript

import "testing"

func TestAPhraseIsTakenOutWithItsSentence(t *testing.T) {
	for name, tc := range map[string]struct{ in, phrase, want string }{
		"last sentence":       {"Торт взял 120 г, обычный кусок. Если торт весил иначе — скажи, пересчитаю.", "Если торт весил иначе — скажи, пересчитаю", "Торт взял 120 г, обычный кусок."},
		"own paragraph":       {"Итог 2533 ккал.\n\nЧто именно тебе кажется нереалистичным?", "Что именно тебе кажется нереалистичным?", "Итог 2533 ккал."},
		"between paragraphs":  {"Итог 2533 ккал.\n\nЕсли что-то не так, скажи.\n\nБелок 45 г.", "Если что-то не так, скажи.", "Итог 2533 ккал.\n\nБелок 45 г."},
		"clause after a dash": {"Торт взял 120 г — если весил иначе, скажи.\nЛапша 483 ккал.", "если весил иначе, скажи", "Торт взял 120 г.\nЛапша 483 ккал."},
		"clause in brackets":  {"Торт 120 г (если весил иначе, скажи). Лапша 483 ккал.", "если весил иначе, скажи", "Торт 120 г. Лапша 483 ккал."},
		"line of a list":      {"- Торт 120 г\n- Поправь, если не так\n- Лапша 483 ккал", "Поправь, если не так", "- Торт 120 г\n- Лапша 483 ккал"},
		"decimals stay whole": {"Капучино 0.3 л, 81 ккал. Если было не 0.3, скажи.", "Если было не 0.3, скажи.", "Капучино 0.3 л, 81 ккал."},
		"bold and case":       {"Итог 2533. **Подтверди** порцию торта!", "подтверди порцию торта", "Итог 2533."},
		"nothing else":        {"Что именно не так?", "Что именно не так?", ""},
	} {
		if got, cut := Without(tc.in, tc.phrase); !cut || got != tc.want {
			t.Errorf("%s: %q, %v, want %q", name, got, cut, tc.want)
		}
	}
}

func TestAPhraseThatIsNotThereChangesNothing(t *testing.T) {
	const text = "Торт взял 120 г. Итог 2533 ккал."
	for _, phrase := range []string{"", "торт", "скажи, сколько весил торт", " … "} {
		if got, cut := Without(text, phrase); cut || got != text {
			t.Errorf("%q: %q, %v", phrase, got, cut)
		}
	}
}
