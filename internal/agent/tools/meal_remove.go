package tools

import (
	"fmt"
	"hash/crc32"
	"strings"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	removalHeld  = "Пока ничего не удалено и не изменено. Из записи #%s за %s «%s» исчезнет%s:\n%s%s\nЕсли он просит удалить именно эту еду, повтори тот же вызов с confirm=\"%s\". Если его слова не о дневнике еды (сообщение, задача, напоминание), не удаляй."
	wholeRecord  = " всё, что в ней есть"
	askedInWords = "Делается по его словам: «%s»"
	askedByNone  = "Сейчас он ничего не писал: это не его просьба."
)

func (s Scope) confirmRemoval(open models.OpenEstimate, in mealEdit) error {
	var gone []models.MealLine
	for _, c := range in.Changes {
		if !c.Remove {
			continue
		}
		at, err := rowNumber(open.Lines, c)
		if err != nil {
			return err
		}
		gone = append(gone, open.Lines[at])
	}
	whole := len(gone) == len(open.Lines)
	if len(gone) == 0 || len(gone) < 2 && !whole {
		return nil
	}
	code := removalCode(open.Record, gone)
	if strings.TrimSpace(in.Confirm) == code {
		return nil
	}
	when := dayWords(open.Date)
	if !open.RecordedAt.IsZero() {
		when += ", " + open.RecordedAt.In(s.Now().Location()).Format("15:04")
	}
	scope := ""
	if whole {
		scope = wholeRecord
	}
	var list strings.Builder
	for _, l := range gone {
		fmt.Fprintf(&list, "%s — %.0f г, %.0f ккал\n", l.Name, l.Grams, l.Kcal)
	}
	fmt.Fprintf(&list, "Всего %.0f ккал.\n", totalOf(gone).Kcal)
	asked := askedByNone
	if words := strings.TrimSpace(s.Asked); words != "" {
		asked = fmt.Sprintf(askedInWords, words)
	}
	return fmt.Errorf(removalHeld, open.Number, when, open.Title, scope, list.String(), asked, code)
}

func removalCode(record string, gone []models.MealLine) string {
	text := record
	for _, l := range gone {
		text += fmt.Sprintf("|%s %.0f", l.Name, l.Kcal)
	}
	return fmt.Sprintf("%08x", crc32.ChecksumIEEE([]byte(text)))
}
