package brand

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
)

func pdfOf(content string) []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 600 800] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	}
	offsets := make([]int, len(objects))
	for i, object := range objects {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, object)
	}
	table := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, at := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", at)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, table)
	return b.Bytes()
}

const menuTable = `BT /F1 10 Tf
1 0 0 1 300 700 Tm [(1) -20 (2,) 15 (5)] TJ
1 0 0 1 40 700 Tm (Zorvex strips) Tj
1 0 0 1 200 701 Tm (110) Tj
1 0 0 1 340 700 Tm (20) Tj
40 0 Td (55) Tj
40 0 Td (452) Tj
1 0 0 1 40 680 Tm (Zorvex fries) Tj
1 0 0 1 200 680 Tm (120) Tj
ET`

func TestATableInAPDFIsReadRowByRow(t *testing.T) {
	text, err := readPDF(bytes.NewReader(pdfOf(menuTable)))
	if err != nil {
		t.Fatal(err)
	}
	if want := "Zorvex strips 110 12,5 20 55 452\nZorvex fries 120\n"; text != want {
		t.Errorf("read %q, want %q", text, want)
	}
	if _, err := readPDF(strings.NewReader("%PDF-1.4 broken")); err == nil || transientFetch(err) {
		t.Errorf("a broken file: %v", err)
	}
}

func TestTheMakersOwnTableForHisCountryDecides(t *testing.T) {
	maker := goodClaim("http://"+siteA+"/menu.pdf").with("maker", true).with("local", true).with("per_g", 110).with("pack_g", 110).with("quote", "Zorvex strips 110 12,5 20 55 452")
	shop := func(site string) pageClaim {
		return goodClaim("http://"+site+"/zorvex").with("kcal", 300).with("fat", 10).with("carbs", 40).with("pack_g", 90).with("quote", "на 100 г: белки 12,5 г, жиры 10 г, углеводы 40 г, 300 ккал, 90 г")
	}
	for name, tc := range map[string]struct {
		maker     pageClaim
		kcal, own float64
	}{
		"for his country":     {maker: maker, kcal: 410.9, own: 110},
		"for another country": {maker: maker.with("local", false), kcal: 300, own: 90},
	} {
		w := newWorld(t, answering(replyWith([]pageClaim{shop(siteB), shop(siteC), tc.maker})))
		w.site.serveRaw(siteA+"/menu.pdf", sitePage{contentType: "application/pdf", raw: pdfOf(menuTable)})
		w.site.serveHTML(siteB+"/zorvex", nutritionHTML("100", "300", "12,5", "10", "40")+" 90 г")
		w.site.serveHTML(siteC+"/zorvex", nutritionHTML("100", "300", "12,5", "10", "40")+" 90 г")
		food, ok, err := w.finder.Find(context.Background(), zorvexQuery())
		if err != nil || !ok || !near(food.Kcal, tc.kcal) || food.PackGrams != tc.own {
			t.Errorf("%s: %+v, ok=%v err=%v", name, food, ok, err)
		}
	}
}

func TestAMarkIsRecognisedByItsSound(t *testing.T) {
	for _, tc := range []struct {
		text, said string
		want       bool
	}{
		{"Cremobon Клён-пекан", "кремобон", true},
		{"Doritos Nacho Cheese", "доритос", true},
		{"КремоБон торт", "Cremobon", true},
		{"Crembo", "кремобон", false},
		{"Лейс", "доритос", false},
	} {
		if got := mentionsBrand(tc.text, Query{Said: tc.said}); got != tc.want {
			t.Errorf("%q about %q: %v", tc.text, tc.said, got)
		}
	}
}
