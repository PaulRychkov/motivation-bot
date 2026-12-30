package brand

import (
	"context"
	"strings"
	"testing"
)

func TestAWeightAndACountMakeAPairOnlyWhenPrintedTogether(t *testing.T) {
	for name, c := range map[string]struct {
		text                string
		pack, piece, pieces float64
		wantPiece, wantIn   float64
	}{
		"the count of another product": {text: "Зорвекс 300 г 899 руб. Зорвекс пирамида 17 шт", pack: 300, pieces: 17},
		"a stitched quote":             {text: "Масса 300 г … 17 шт", pack: 300, pieces: 17},
		"a price is not a weight":      {text: "Масса 300 г. Цена 120. Скидка на 300 руб, 17 шт", pack: 300, pieces: 17},
		"a table with units on top":    {text: "Стрипсы (2) 72 12,0", pack: 72, pieces: 2, wantIn: 2},
		"a box and its pieces":         {text: "Зорвекс 212,5 г (17 шт)", pack: 212.5, pieces: 17, wantIn: 17},
		"a box and pieces in words":    {text: "Вес 200 г, в упаковке 16 шт.", pack: 200, pieces: 16, wantIn: 16},
		"a serving of three":           {text: "Порция 3 шт (25 г)", piece: 25, pieces: 3, wantPiece: 8.3},
		"a serving of three by sign":   {text: "3 пластинки = 25 г", piece: 25, wantPiece: 8.3},
		"a serving of three reversed":  {text: "Порция 25 г (3 шт.) содержит", piece: 25, wantPiece: 8.3},
		"a serving named by a dash":    {text: "Порция 3 шт — 25 г", piece: 25, wantPiece: 8.3},
		"a serving weight first":       {text: "1 порция (25 г) = 3 пластинки", piece: 25, wantPiece: 8.3},
		"a listing of bars by a dash":  {text: "Батончики 12 шт - 60 г", piece: 60, wantPiece: 60},
		"bars of one weight":           {text: "Батончик 30 г х 5 шт", piece: 30, pieces: 5, wantPiece: 30, wantIn: 5},
		"bars listed by count":         {text: "Батончик 60 г, 12 шт", piece: 60, pieces: 12, wantPiece: 60, wantIn: 12},
		"pieces counted by the piece":  {text: "Набор 5 шт по 30 г", piece: 30, pack: 30, pieces: 5, wantPiece: 30, wantIn: 5},
	} {
		piece, pieces := boundWeights(c.text, c.pack, c.piece, c.pieces)
		if piece != c.wantPiece || pieces != c.wantIn {
			t.Errorf("%s: piece %v and %v pieces, want %v and %v", name, piece, pieces, c.wantPiece, c.wantIn)
		}
	}
}

func boxPage(rest string) string {
	return strings.Replace(zorvexPage(), "</body>", "<p>"+rest+"</p></body>", 1)
}

func TestTheBoxOfOneProductIsNotDividedByTheCountOfAnother(t *testing.T) {
	product := replyWith([]pageClaim{goodClaim("http://"+siteA+"/zorvex").with("pack_g", 300).with("pieces", 17)})
	w := newWorld(t, searchingPieces(product, piecesReply()))
	w.site.serveHTML(siteA+"/zorvex", boxPage("Масса 300 г, цена 899 руб. Пирамида 17 шт"))

	food, ok, err := w.finder.Find(context.Background(), zorvexQuery())
	if err != nil || !ok || food.PackGrams != 300 || food.Pieces != 0 || food.PieceGrams != 0 {
		t.Fatalf("ok=%v err=%v pack %v pieces %d piece %v", ok, err, food.PackGrams, food.Pieces, food.PieceGrams)
	}
}

func TestTheBoxIsNotTakenForOnePieceWhenPiecesAreCounted(t *testing.T) {
	product := replyWith([]pageClaim{goodClaim("http://" + siteA + "/zorvex")})
	box := pageClaim{"url": "http://" + siteB + "/zorvex", "title": "Зорвекс 300 г", "pack_g": 300, "quote": "Зорвекс 300 г"}
	w := newWorld(t, searchingWeight(product, piecesReply(box)))
	w.site.serveHTML(siteA+"/zorvex", zorvexPage())
	w.site.serveHTML(siteB+"/zorvex", "<html><body><h1>Сухарики зорвекс лосось сыр 300 г</h1></body></html>")
	q := zorvexQuery()
	q.Unweighed, q.Counted = true, true

	food, ok, err := w.finder.Find(context.Background(), q)
	if err != nil || !ok || food.PackGrams != 300 || food.PieceGrams != 0 {
		t.Fatalf("ok=%v err=%v pack %v piece %v", ok, err, food.PackGrams, food.PieceGrams)
	}
}

func TestThePieceIsReadOffTheBoxesOfOnePage(t *testing.T) {
	for name, c := range map[string]struct {
		text string
		want float64
	}{
		"boxes of one sweet":        {text: "Набор Из 3 Конфет\n37,5г\nПодробнее\nНабор Из 10 Конфет\n125г\nПодробнее\nНабор Из 16 Конфет\n200г", want: 12.5},
		"two boxes are not enough":  {text: "Набор Из 3 Конфет\n37,5г\nПодробнее\nНабор Из 10 Конфет\n125г"},
		"boxes of different sweets": {text: "Набор из 3 конфет 37,5 г. Набор из 10 конфет 180 г. Набор из 16 конфет 110 г"},
		"the same box three times":  {text: "10 конфет 125 г; 10 конфет 125 г; 10 конфет 125 г"},
		"a piece named by itself":   {text: "3 шт по 30 г; 5 шт по 30 г; 9 шт по 30 г"},
	} {
		if got := pieceOfBoxes(c.text); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func TestABoxPrintedAsPiecesTimesWeightIsSplit(t *testing.T) {
	text := "Зорвекс батончик какао 5x30 g, 150 g"
	if !countsPieces(text, 5) || countsPieces(text, 3) {
		t.Fatal("the count before the weight is not read")
	}
	one := claim{}
	one.PieceGrams.Value, one.Pieces.Value, one.PackGrams.Value = 30, 5, 150
	read := one.printedWeight(text, false)
	piece, pieces := split(150, []printedClaim{{pack: 150}, read})
	if read.pack != 150 || piece != 30 || pieces != 5 {
		t.Fatalf("pack %v, piece %v, pieces %v", read.pack, piece, pieces)
	}
	if piece, pieces = split(150, []printedClaim{{pack: 150, one: 50, count: 5}}); piece != 0 || pieces != 0 {
		t.Fatalf("a split that does not add up was taken: %v %v", piece, pieces)
	}
}

func TestTheWeightOfAPieceIsAskedOfTheWeigher(t *testing.T) {
	w := newWorld(t, answering(replyWith([]pageClaim{goodClaim("http://" + siteA + "/zorvex")})))
	w.site.serveHTML(siteA+"/zorvex", zorvexPage())
	w.finder.Model, w.finder.Weigher = "test/reader", "test/weigher"
	q := zorvexQuery()
	q.Unweighed = true
	w.finder.FindAll(context.Background(), []Query{q})
	seen := map[string]bool{}
	for i := range w.llm.calls() {
		r := w.llm.request(i)
		seen[r.Model] = true
		if weighs := strings.Contains(r.Messages[0].Content, "сколько весит"); weighs != (r.Model == "test/weigher") {
			t.Errorf("request %d went to %s", i, r.Model)
		}
	}
	if !seen["test/reader"] || !seen["test/weigher"] {
		t.Fatalf("asked %v", seen)
	}
}
