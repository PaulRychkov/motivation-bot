package brand

import (
	"bytes"
	"cmp"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/ledongthuc/pdf"
)

const (
	pdfPagesAtMost = 60
	letterWidth    = 0.5
	letterGap      = 0.3
	lineSlack      = 0.4
	widthUnits     = 1000
)

func readPDF(from io.Reader) (text string, err error) {
	body, err := io.ReadAll(io.LimitReader(from, pdfBytesAtMost))
	if err != nil {
		return "", err
	}
	defer func() {
		if broken := recover(); broken != nil {
			text, err = "", fmt.Errorf("%w: %v", errNotHTML, broken)
		}
	}()
	document, err := pdf.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return "", fmt.Errorf("%w: %w", errNotHTML, err)
	}
	var b strings.Builder
	for i := 1; i <= min(document.NumPage(), pdfPagesAtMost); i++ {
		b.WriteString(linesOf(piecesOf(document.Page(i))))
	}
	return b.String(), nil
}

type piece struct {
	x, y, end, size float64
	text            string
}

func linesOf(pieces []piece) string {
	slices.SortStableFunc(pieces, func(a, b piece) int { return cmp.Compare(b.y, a.y) })
	var b strings.Builder
	for len(pieces) > 0 {
		row := 1
		for row < len(pieces) && pieces[0].y-pieces[row].y <= lineSlack*pieces[0].size {
			row++
		}
		b.WriteString(lineOf(pieces[:row]) + "\n")
		pieces = pieces[row:]
	}
	return b.String()
}

func lineOf(row []piece) string {
	slices.SortStableFunc(row, func(a, b piece) int { return cmp.Compare(a.x, b.x) })
	var b strings.Builder
	for i, p := range row {
		if i > 0 && math.Abs(p.x-row[i-1].end) > letterGap*p.size {
			b.WriteByte(' ')
		}
		b.WriteString(p.text)
	}
	return strings.Join(strings.Fields(spaceLikeRunes.Replace(b.String())), " ")
}

type placement [6]float64

var unmoved = placement{1, 0, 0, 1, 0, 0}

func (m placement) within(n placement) placement {
	return placement{
		m[0]*n[0] + m[1]*n[2], m[0]*n[1] + m[1]*n[3],
		m[2]*n[0] + m[3]*n[2], m[2]*n[1] + m[3]*n[3],
		m[4]*n[0] + m[5]*n[2] + n[4], m[4]*n[1] + m[5]*n[3] + n[5],
	}
}

type typeface struct {
	font    pdf.Font
	letters pdf.TextEncoding
	wide    bool
}

func (t typeface) width(raw, text string) float64 {
	total := 0.0
	if !t.wide {
		for i := range len(raw) {
			total += t.font.Width(int(raw[i])) / widthUnits
		}
	}
	if total <= 0 {
		total = letterWidth * float64(utf8.RuneCountInString(text))
	}
	return total
}

type pen struct {
	page       placement
	at, line   placement
	face       typeface
	size, lead float64
}

func (p *pen) moved(x, y float64) {
	p.line = placement{1, 0, 0, 1, x, y}.within(p.line)
	p.at = p.line
}

func (p *pen) wrote(raw string) piece {
	text := raw
	if p.face.letters != nil {
		text = p.face.letters.Decode(raw)
	}
	from := p.at.within(p.page)
	p.at = placement{1, 0, 0, 1, p.size * p.face.width(raw, text), 0}.within(p.at)
	return piece{x: from[4], y: from[5], end: p.at.within(p.page)[4], size: math.Abs(p.size * math.Hypot(from[2], from[3])), text: text}
}

func piecesOf(page pdf.Page) []piece {
	contents := page.V.Key("Contents")
	if page.V.IsNull() || contents.Kind() == pdf.Null {
		return nil
	}
	faces := map[string]typeface{}
	for _, name := range page.Fonts() {
		font := page.Font(name)
		faces[name] = typeface{font: font, letters: font.Encoder(), wide: font.V.Key("Subtype").Name() == "Type0"}
	}
	var out []piece
	var saved []pen
	now := pen{page: unmoved, at: unmoved, line: unmoved}
	pdf.Interpret(contents, func(stack *pdf.Stack, op string) {
		given := operands(stack)
		numbers := make([]float64, len(given))
		for i, v := range given {
			numbers[i] = v.Float64()
		}
		last := len(given) - 1
		switch {
		case op == "q":
			saved = append(saved, now)
		case op == "Q" && len(saved) > 0:
			now, saved = saved[len(saved)-1], saved[:len(saved)-1]
		case op == "cm" && len(given) >= 6:
			now.page = placement(numbers[last-5:]).within(now.page)
		case op == "BT":
			now.at, now.line = unmoved, unmoved
		case op == "Tm" && len(given) >= 6:
			now.line = placement(numbers[last-5:])
			now.at = now.line
		case op == "TL" && last >= 0:
			now.lead = numbers[last]
		case (op == "Td" || op == "TD") && len(given) >= 2:
			if op == "TD" {
				now.lead = -numbers[last]
			}
			now.moved(numbers[last-1], numbers[last])
		case op == "T*":
			now.moved(0, -now.lead)
		case op == "Tf" && len(given) >= 2:
			now.face, now.size = faces[given[last-1].Name()], numbers[last]
		case (op == "'" || op == `"`) && last >= 0:
			now.moved(0, -now.lead)
			out = append(out, now.wrote(given[last].RawString()))
		case op == "Tj" && last >= 0:
			out = append(out, now.wrote(given[last].RawString()))
		case op == "TJ" && last >= 0:
			for i := range given[last].Len() {
				part := given[last].Index(i)
				if part.Kind() == pdf.String {
					out = append(out, now.wrote(part.RawString()))
					continue
				}
				now.at = placement{1, 0, 0, 1, -part.Float64() / widthUnits * now.size, 0}.within(now.at)
			}
		}
	})
	return out
}

func operands(stack *pdf.Stack) []pdf.Value {
	out := make([]pdf.Value, stack.Len())
	for i := len(out) - 1; i >= 0; i-- {
		out[i] = stack.Pop()
	}
	return out
}
