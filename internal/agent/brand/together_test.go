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
