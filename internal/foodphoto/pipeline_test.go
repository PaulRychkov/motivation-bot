package foodphoto

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

const cleanReply = `{"scene":{"kind":"food","text":"тарелка"},"photos":[{"i":1,"role":"overview","view":"top","meal":1}],"items":[
{"id":"a","name_ru":"куриная грудка жареная","group":"poultry","state":"fried","photo":1,"grams":{"low":110,"likely":150,"high":190},"visible_fat":"glossy"},
{"id":"b","name_ru":"рис отварной","group":"refined_grains","state":"boiled","photo":1,"grams":{"low":120,"likely":180,"high":240}}]}`

type scripted struct {
	mu      sync.Mutex
	replies []string
	asked   []openrouter.ChatRequest
}

func (s *scripted) ask(_ context.Context, req openrouter.ChatRequest) (openrouter.Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = append(s.asked, req)
	if len(s.replies) == 0 {
		return openrouter.Message{}, errors.New("the model has no more replies")
	}
	next := s.replies[0]
	s.replies = s.replies[1:]
	return openrouter.Message{Role: "assistant", Content: next}, nil
}

func newPipeline(t *testing.T, replies ...string) (*Pipeline, *scripted) {
	t.Helper()
	tables, err := portion.DefaultTables()
	if err != nil {
		t.Fatal(err)
	}
	model := &scripted{replies: replies}
	return &Pipeline{Tables: tables, Ask: model.ask, Model: "vision", Prompt: "groups {{groups}}; shapes {{shapes}}; states {{states}}"}, model
}

func input(images ...string) Input {
	if len(images) == 0 {
		images = []string{"data:image/png;base64,AAAA"}
	}
	return Input{Images: images, Caption: "обед"}
}

func TestACleanReplyIsReconciledWithOneRequest(t *testing.T) {
	p, model := newPipeline(t, cleanReply)
	out, err := p.Analyze(context.Background(), input())
	if err != nil {
		t.Fatal(err)
	}
	if out.Requests != 1 || len(model.asked) != 1 || !out.Result.Food || len(out.Result.Meals) != 1 || len(out.Result.Meals[0].Items) != 2 {
		t.Fatalf("outcome %+v", out)
	}
	req := model.asked[0]
	if req.Model != "vision" || req.Temperature == nil || len(req.Messages) != 2 {
		t.Fatalf("request %+v", req)
	}
	system := req.Messages[0].Content
	for _, want := range []string{"refined_grains", "heap_cap", "deep_fried"} {
		if !strings.Contains(system, want) {
			t.Errorf("the prompt has no %q: %s", want, system)
		}
	}
	if strings.Contains(system, "{{") {
		t.Errorf("a placeholder is left: %s", system)
	}
	if user := req.Messages[1]; len(user.Images) != 1 || !strings.Contains(user.Content, "Снимков: 1") || !strings.Contains(user.Content, "обед") {
		t.Errorf("user message %+v", user)
	}
}

func TestBrokenJSONIsRepairedWithoutAnotherRequest(t *testing.T) {
	broken := `Конечно! {'scene': {'kind': 'food'}, 'items': [{'name_ru': 'рис', 'grams': {'likely': 150,},},],` + "\n"
	p, model := newPipeline(t, broken)
	out, err := p.Analyze(context.Background(), input())
	if err != nil {
		t.Fatal(err)
	}
	if len(model.asked) != 1 || len(out.Result.Meals) != 1 || out.Result.Meals[0].Items[0].Likely != 150 {
		t.Fatalf("outcome %+v", out)
	}
}

func TestAReplyWithoutJSONIsAskedAgainOnceWithAStrictReminder(t *testing.T) {
	p, model := newPipeline(t, "Не могу этого сделать.", cleanReply)
	out, err := p.Analyze(context.Background(), input())
	if err != nil {
		t.Fatal(err)
	}
	if out.Requests != 2 || len(model.asked) != 2 || len(out.Problems) == 0 {
		t.Fatalf("outcome %+v", out)
	}
	if again := model.asked[1].Messages[1].Content; !strings.Contains(again, retryNotice) || !strings.Contains(again, "JSON") {
		t.Errorf("the second request does not remind about JSON: %q", again)
	}
	if len(model.asked[1].Messages[1].Images) != 1 {
		t.Error("the second request has no image")
	}
}

func TestTwoRepliesWithoutJSONAreAnError(t *testing.T) {
	p, model := newPipeline(t, "Нет.", "И снова нет.")
	_, err := p.Analyze(context.Background(), input())
	if !errors.Is(err, portion.ErrNoJSON) || len(model.asked) != 2 {
		t.Fatalf("error %v after %d requests", err, len(model.asked))
	}
}

func TestOnlyWhatIsMissingIsAskedTheSecondTime(t *testing.T) {
	first := `{"scene":{"kind":"food"},"items":[{"id":"a","name_ru":"рис отварной","group":"refined_grains","state":"boiled"},{"id":"b","name_ru":"курица жареная","group":"poultry","state":"fried","grams":{"likely":150}}]}`
	patch := `{"items":[{"id":"a","grams":{"low":120,"likely":180,"high":240}}]}`
	p, model := newPipeline(t, first, patch)
	out, err := p.Analyze(context.Background(), input())
	if err != nil {
		t.Fatal(err)
	}
	if out.Requests != 2 || len(model.asked) != 2 {
		t.Fatalf("%d requests", len(model.asked))
	}
	msgs := model.asked[1].Messages
	if len(msgs) != 4 || msgs[2].Role != "assistant" || msgs[2].Content != first || msgs[3].Role != "user" {
		t.Fatalf("messages of the second request: %+v", msgs)
	}
	ask := msgs[3].Content
	if !strings.Contains(ask, "a (рис отварной)") || !strings.Contains(ask, "grams, shape, dims_cm") || strings.Contains(ask, "курица") {
		t.Errorf("the second question: %s", ask)
	}
	items := out.Result.Meals[0].Items
	if len(items) != 2 || items[0].Likely != 180 || items[1].Likely != 150 {
		t.Errorf("items %+v", items)
	}
}

func TestAFailedGapRequestKeepsTheFirstAnswer(t *testing.T) {
	first := `{"scene":{"kind":"food"},"items":[{"id":"a","name_ru":"рис отварной","group":"refined_grains","state":"boiled"}]}`
	p, _ := newPipeline(t, first, "не JSON")
	out, err := p.Analyze(context.Background(), input())
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Result.Meals) != 1 || len(out.Problems) == 0 {
		t.Errorf("outcome %+v", out)
	}
}

func TestARepeatedPhotoIsServedFromTheCache(t *testing.T) {
	p, model := newPipeline(t, cleanReply)
	p.Cache = &MemoryCache{Limit: 4}
	if _, err := p.Analyze(context.Background(), input()); err != nil {
		t.Fatal(err)
	}
	out, err := p.Analyze(context.Background(), input())
	if err != nil {
		t.Fatal(err)
	}
	if out.Requests != 0 || out.Cached != 1 || len(model.asked) != 1 || len(out.Result.Meals) != 1 {
		t.Fatalf("outcome %+v, %d requests", out, len(model.asked))
	}
	if other, err := p.Analyze(context.Background(), input("data:image/png;base64,BBBB")); err == nil || other.Cached != 0 {
		t.Errorf("another photo was served from the cache: %+v, %v", other, err)
	}
}

func TestTheCacheKeepsOnlyReadableReplies(t *testing.T) {
	p, _ := newPipeline(t, "Нет.", cleanReply)
	cache := &MemoryCache{}
	p.Cache = cache
	if _, err := p.Analyze(context.Background(), input()); err != nil {
		t.Fatal(err)
	}
	if len(cache.entries) != 1 {
		t.Errorf("%d cached replies", len(cache.entries))
	}
}

func TestANonFoodPhotoIsDescribedAsText(t *testing.T) {
	p, _ := newPipeline(t, `{"scene":{"kind":"other","text":"экран весов: 78,4 кг"}}`)
	out, err := p.Analyze(context.Background(), input())
	if err != nil {
		t.Fatal(err)
	}
	text, blocks := p.Describe(context.Background(), out, 1)
	if out.Result.Food || text != "\n[на фото: экран весов: 78,4 кг]" || blocks != nil {
		t.Errorf("text %q, blocks %v", text, blocks)
	}
}

func TestAnEmptyNonFoodAnswerIsAFailure(t *testing.T) {
	p, _ := newPipeline(t, `{"scene":{"kind":"other"}}`)
	out, err := p.Analyze(context.Background(), input())
	if err != nil {
		t.Fatal(err)
	}
	if text, _ := p.Describe(context.Background(), out, 1); text != Failed {
		t.Errorf("text %q", text)
	}
}

func TestNoImagesIsAnError(t *testing.T) {
	p, _ := newPipeline(t, cleanReply)
	if _, err := p.Analyze(context.Background(), Input{}); !errors.Is(err, ErrNoImages) {
		t.Errorf("error %v", err)
	}
}

func TestAModelFailureIsReturned(t *testing.T) {
	p, _ := newPipeline(t)
	if _, err := p.Analyze(context.Background(), input()); err == nil {
		t.Error("no error")
	}
}

func TestALiveRequestWaitsForTheLimitAndSaysSo(t *testing.T) {
	p, model := newPipeline(t, cleanReply, cleanReply)
	p.Pace = NewPacer(1, time.Hour)
	if _, err := p.Analyze(context.Background(), input()); err != nil {
		t.Fatal(err)
	}
	var queued []int
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	in := input("data:image/png;base64,CCCC")
	in.Priority = Live
	in.Waiting = func(n int) { queued = append(queued, n) }
	if _, err := p.Analyze(ctx, in); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error %v", err)
	}
	if len(queued) != 1 || queued[0] != 1 || len(model.asked) != 1 {
		t.Errorf("queue notices %v, %d requests", queued, len(model.asked))
	}
}

type fakeFoods struct{}

func (fakeFoods) Search(context.Context, string, int) ([]portion.Food, error) {
	return []portion.Food{{ID: "f1", Name: "Рис варёный", Match: 1, Per100: portion.Nutrients{"kcal": 130, "protein": 2.7, "fat": 0.3, "carbs": 28, "fiber": 0.4}}}, nil
}

func TestThePhotoBecomesBlocksForLogMeal(t *testing.T) {
	p, _ := newPipeline(t, cleanReply)
	p.Catalogue = fakeFoods{}
	out, err := p.Analyze(context.Background(), input())
	if err != nil {
		t.Fatal(err)
	}
	text, blocks := p.Describe(context.Background(), out, 1)
	if len(blocks) != 1 || blocks[0].Number != 1 || len(blocks[0].Items) != 2 || blocks[0].Eaten {
		t.Fatalf("blocks %+v", blocks)
	}
	chicken, rice := blocks[0].Items[0], blocks[0].Items[1]
	if chicken.Name != "куриная грудка жареная" || chicken.Guess != 150 || chicken.GuessLow <= 0 || chicken.GuessLow >= 150 || chicken.GuessHigh <= 150 || chicken.Grams != 0 {
		t.Errorf("chicken %+v", chicken)
	}
	if len(chicken.Flags) != 1 || chicken.Flags[0] != "на масле" || chicken.Group != "poultry" || chicken.State != "fried" {
		t.Errorf("chicken flags %+v", chicken)
	}
	if rice.Food != "Рис варёный" || rice.Per100["kcal"] != 130 || rice.Per100["protein"] != 2.7 || rice.Per100["fiber"] != 0.4 {
		t.Errorf("rice %+v", rice)
	}
	for _, want := range []string{"Блок 1", "куриная грудка жареная: 150 г (", "рис отварной: 180 г (", "photo=1", "items не переписывай"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in the text: %s", want, text)
		}
	}
	if strings.Contains(text, `"items"`) || strings.Contains(text, "guess_low") {
		t.Errorf("the text repeats the JSON of the block: %s", text)
	}
}

func TestSeveralMealsAreSeveralBlocks(t *testing.T) {
	reply := `{"scene":{"kind":"food"},"photos":[{"i":1,"view":"top","meal":1},{"i":2,"view":"top","meal":2}],"items":[
{"id":"a","name_ru":"рис отварной","group":"refined_grains","state":"boiled","photo":1,"grams":{"likely":180}},
{"id":"b","name_ru":"суп","group":"ready_dishes","photo":2,"grams":{"likely":300}}]}`
	p, _ := newPipeline(t, reply)
	out, err := p.Analyze(context.Background(), input("data:image/png;base64,AAAA", "data:image/png;base64,BBBB"))
	if err != nil {
		t.Fatal(err)
	}
	text, blocks := p.Describe(context.Background(), out, 2)
	if len(blocks) != 2 || blocks[0].Number != 1 || blocks[1].Number != 2 || blocks[1].Items[0].Name != "суп" {
		t.Fatalf("blocks %+v", blocks)
	}
	for _, want := range []string{"Блок 1 из 2", "Блок 2 из 2", "photo=1 и отдельно с photo=2"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in the text: %s", want, text)
		}
	}
}

func TestAnEatenBlockSaysSo(t *testing.T) {
	reply := `{"scene":{"kind":"food"},"photos":[{"i":1,"role":"before","view":"top","meal":1},{"i":2,"role":"after","view":"top","meal":1}],"items":[
{"id":"a","name_ru":"рис отварной","group":"refined_grains","state":"boiled","photo":1,"grams":{"likely":300}},
{"id":"b","name_ru":"рис отварной","group":"refined_grains","state":"boiled","photo":2,"grams":{"likely":100}}]}`
	p, _ := newPipeline(t, reply)
	out, err := p.Analyze(context.Background(), input("data:image/png;base64,AAAA", "data:image/png;base64,BBBB"))
	if err != nil {
		t.Fatal(err)
	}
	text, blocks := p.Describe(context.Background(), out, 2)
	if len(blocks) != 1 || !blocks[0].Eaten || blocks[0].Items[0].Guess != 200 || !strings.Contains(text, "съедено: до еды минус после еды") {
		t.Errorf("blocks %+v, text %s", blocks, text)
	}
}

func TestAPackWeightGoesToTheBlockAsStatedGrams(t *testing.T) {
	reply := `{"scene":{"kind":"food"},"items":[{"id":"a","name_ru":"йогурт","group":"dairy","photo":1,"pack":{"net_g":330,"per100":{"kcal":59,"protein":3.5,"fat":1,"carbs":9}}}]}`
	p, _ := newPipeline(t, reply)
	out, err := p.Analyze(context.Background(), input())
	if err != nil {
		t.Fatal(err)
	}
	text, blocks := p.Describe(context.Background(), out, 1)
	item := blocks[0].Items[0]
	if item.Grams != 330 || item.Guess != 0 || item.Per100["kcal"] != 59 || item.Food != "" || !strings.Contains(text, "йогурт: 330 г") {
		t.Errorf("item %+v, text %s", item, text)
	}
}

func TestReplaysKeepEveryReply(t *testing.T) {
	first := `{"scene":{"kind":"food"},"items":[{"id":"a","name_ru":"рис отварной","group":"refined_grains","state":"boiled"}]}`
	patch := `{"items":[{"id":"a","grams":{"likely":180}}]}`
	p, _ := newPipeline(t, first, patch)
	out, err := p.Analyze(context.Background(), input())
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Replies) != 2 || out.Replies[0] != first || out.Replies[1] != patch {
		t.Fatalf("replies %v", out.Replies)
	}
	again, _ := newPipeline(t, out.Replies...)
	second, err := again.Analyze(context.Background(), input())
	if err != nil || second.Result.Meals[0].Items[0].Likely != 180 {
		t.Errorf("replay %+v, %v", second, err)
	}
}
