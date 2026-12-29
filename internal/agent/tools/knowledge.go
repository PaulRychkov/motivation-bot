package tools

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	sectionsFound   = 3
	stemLetters     = 5
	exactLetters    = 2
	endingLetters   = 2
	titleWeight     = 3
	keyWeight       = 4
	studiesFound    = 4
	shortestQuery   = 3
	reviewsOnly     = " AND (systematic review[pt] OR meta-analysis[pt])"
	abstractLetters = 900
	researchEvery   = 350 * time.Millisecond
	researchLimit   = 2 << 20
	pubmed          = "https://eutils.ncbi.nlm.nih.gov/entrez/eutils"
)

type section struct {
	topic string
	title string
	keys  [][]string
	text  string
}

type Knowledge struct {
	sections []section
}

func LoadKnowledge(fsys fs.FS) (*Knowledge, error) {
	files, err := fs.Glob(fsys, "*.md")
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	k := &Knowledge{}
	for _, file := range files {
		raw, err := fs.ReadFile(fsys, file)
		if err != nil {
			return nil, err
		}
		head, rest, _ := strings.Cut(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n## ")
		topic := strings.TrimSpace(strings.TrimPrefix(head, "# "))
		for _, part := range strings.Split(rest, "\n## ") {
			title, body, _ := strings.Cut(part, "\n")
			keys, text, ok := strings.Cut(strings.TrimPrefix(body, "keys:"), "\n")
			if !ok || !strings.HasPrefix(body, "keys:") || !strings.Contains(text, "https://") {
				return nil, fmt.Errorf("%s: в разделе %q нужны keys и источник", file, title)
			}
			s := section{topic: topic, title: strings.TrimSpace(title), text: strings.TrimSpace(text)}
			for _, key := range strings.Split(keys, ",") {
				if parts := wordsOf(key); len(parts) > 0 {
					s.keys = append(s.keys, parts)
				}
			}
			k.sections = append(k.sections, s)
		}
	}
	if len(k.sections) == 0 {
		return nil, fmt.Errorf("база знаний пуста")
	}
	return k, nil
}

func plainWord(s string) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(s)), "ё", "е")
}

func wordsOf(text string) []string {
	return strings.FieldsFunc(plainWord(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '/' })
}

func sameRoot(a, b string) bool {
	if utf8.RuneCountInString(a) < stemLetters || utf8.RuneCountInString(b) < stemLetters {
		return a == b
	}
	return strings.HasPrefix(b, string([]rune(a)[:stemLetters]))
}

func formOf(word, key string) bool {
	switch n := utf8.RuneCountInString(key); {
	case n >= stemLetters:
		return strings.HasPrefix(word, key)
	case n <= exactLetters:
		return word == key
	default:
		return strings.HasPrefix(word, key) && utf8.RuneCountInString(word)-n <= endingLetters
	}
}

func (s section) keyHits(words []string) (keys, matched int) {
	for _, key := range s.keys {
		missing := func(part string) bool {
			return !slices.ContainsFunc(words, func(w string) bool { return formOf(w, part) })
		}
		if !slices.ContainsFunc(key, missing) {
			keys, matched = keys+1, matched+len(key)
		}
	}
	return keys, matched
}

func (s section) titleHits(words []string) int {
	hits := 0
	for _, t := range wordsOf(s.title) {
		if slices.ContainsFunc(words, func(w string) bool { return utf8.RuneCountInString(w) > 3 && sameRoot(w, t) }) {
			hits++
		}
	}
	return hits
}

func (k *Knowledge) Find(question string) []string {
	words := wordsOf(question)
	type hit struct {
		s           section
		keys, score int
	}
	var hits []hit
	mostKeys := 0
	for _, s := range k.sections {
		if keys, matched := s.keyHits(words); keys > 0 {
			mostKeys = max(mostKeys, keys)
			hits = append(hits, hit{s, keys, matched*keyWeight + s.titleHits(words)*titleWeight})
		}
	}
	hits = slices.DeleteFunc(hits, func(h hit) bool { return 2*h.keys < mostKeys })
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
	var out []string
	for _, h := range hits[:min(len(hits), sectionsFound)] {
		out = append(out, h.s.topic+". "+h.s.title+"\n"+h.s.text)
	}
	return out
}

func (k *Knowledge) Titles() string {
	var b strings.Builder
	for _, s := range k.sections {
		b.WriteString("- " + s.topic + ": " + s.title + "\n")
	}
	return b.String()
}

func (k *Knowledge) Tools(research *Research) *Static {
	s := NewStatic()
	s.Add("health_knowledge",
		"База знаний по питанию, снижению жира, белку, добавкам, сну, тренировкам и боли после них, собранная по исследованиям, со ссылками. Смотри её перед любым советом и оценкой «мало, много, нормально ли» по еде, сну и спорту.",
		obj(map[string]any{"question": prop("string", "о чём узнать, например «сколько белка в дефиците»")}, "question"),
		func(_ context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Question string `json:"question"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			if found := k.Find(in.Question); len(found) > 0 {
				return strings.Join(found, "\n\n"), nil
			}
			return "Такого раздела нет. Есть:\n" + k.Titles() + "Если нужного нет, ищи в исследованиях через research_search.", nil
		})
	s.Add("research_search",
		"Поиск обзоров и мета-анализов в PubMed. Только когда в health_knowledge ответа нет. Запрос на английском, научными словами, без имени и личных данных. Источнику приписывай только то, что есть в показанном тексте аннотации.",
		obj(map[string]any{"query": prop("string", "например «creatine lean mass energy deficit»")}, "query"),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Query string `json:"query"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			return research.Find(ctx, in.Query)
		})
	return s
}

type Research struct {
	base string
	http *http.Client
}

func NewResearch(base string) *Research {
	if base == "" {
		base = pubmed
	}
	return &Research{base: base, http: &http.Client{Timeout: 10 * time.Second}}
}

func (r *Research) get(ctx context.Context, path string, query url.Values) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.base+path+"?"+query.Encode(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := r.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("PubMed недоступен: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("PubMed ответил %s", resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, researchLimit))
}

type text struct {
	Inner string `xml:",innerxml"`
}

func (t text) plain() string {
	var b strings.Builder
	inside := false
	for _, r := range t.Inner {
		switch {
		case r == '<':
			inside = true
		case r == '>':
			inside = false
		case !inside:
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(strings.NewReplacer("&lt;", "<", "&gt;", ">", "&amp;", "&").Replace(b.String()))
}

type abstractPart struct {
	Label    string `xml:"Label,attr"`
	Category string `xml:"NlmCategory,attr"`
	Inner    string `xml:",innerxml"`
}

func (p abstractPart) concludes() bool {
	label := strings.ToUpper(p.Label)
	return p.Category == "CONCLUSIONS" || strings.HasPrefix(label, "CONCLUSION") || label == "INTERPRETATION"
}

func ending(s string) string {
	if r := []rune(s); len(r) > abstractLetters {
		return "[начало обрезано] …" + string(r[len(r)-abstractLetters:])
	}
	return s
}

func abstractView(parts []abstractPart) string {
	var conclusion, rest []string
	for _, p := range parts {
		if p.concludes() {
			conclusion = append(conclusion, text{p.Inner}.plain())
		} else {
			rest = append(rest, text{p.Inner}.plain())
		}
	}
	switch {
	case len(parts) == 0:
		return "  Аннотации нет."
	case len(conclusion) == 0:
		return "  Вывод авторов отдельно не выделен. Аннотация: " + ending(strings.Join(rest, " "))
	}
	view := "  Вывод авторов: " + strings.Join(conclusion, " ")
	if len(rest) > 0 {
		view += "\n  Остальная аннотация: " + ending(strings.Join(rest, " "))
	}
	return view
}

type articles struct {
	List []struct {
		ID       string         `xml:"MedlineCitation>PMID"`
		Title    text           `xml:"MedlineCitation>Article>ArticleTitle"`
		Journal  string         `xml:"MedlineCitation>MedlineJournalInfo>MedlineTA"`
		Year     string         `xml:"MedlineCitation>Article>Journal>JournalIssue>PubDate>Year"`
		Abstract []abstractPart `xml:"MedlineCitation>Article>Abstract>AbstractText"`
	} `xml:"PubmedArticle"`
}

func (r *Research) Find(ctx context.Context, query string) (string, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return "", fmt.Errorf("пустой запрос")
	}
	for _, c := range query {
		if unicode.Is(unicode.Cyrillic, c) {
			return "", fmt.Errorf("запрос нужен на английском, в PubMed аннотации английские")
		}
	}
	ids, asked, err := r.closest(ctx, strings.Fields(query))
	if err != nil {
		return "", err
	}
	if len(ids) == 0 {
		return "В PubMed по этим словам ничего нет даже после сокращения запроса: спроси другими словами или ищи через web_search.", nil
	}
	time.Sleep(researchEvery)
	raw, err := r.get(ctx, "/efetch.fcgi", url.Values{"db": {"pubmed"}, "id": {strings.Join(ids, ",")}, "retmode": {"xml"}})
	if err != nil {
		return "", err
	}
	var found articles
	if err := xml.Unmarshal(raw, &found); err != nil {
		return "", fmt.Errorf("ответ PubMed: %w", err)
	}
	var b strings.Builder
	if asked != query {
		fmt.Fprintf(&b, "По всему запросу ничего, это по словам «%s»: проверь, что исследование о том, что нужно.\n", asked)
	}
	for _, a := range found.List {
		fmt.Fprintf(&b, "- %s (%s, %s) https://pubmed.ncbi.nlm.nih.gov/%s/\n%s\n", a.Title.plain(), a.Journal, a.Year, a.ID, abstractView(a.Abstract))
	}
	return b.String(), nil
}

func (r *Research) closest(ctx context.Context, words []string) ([]string, string, error) {
	least := min(len(words), max(shortestQuery, (len(words)+1)/2))
	for n := len(words); n >= least; n-- {
		asked := strings.Join(words[:n], " ")
		for _, term := range []string{asked + reviewsOnly, asked} {
			ids, err := r.ids(ctx, term)
			if err != nil || len(ids) > 0 {
				return ids, asked, err
			}
			time.Sleep(researchEvery)
		}
	}
	return nil, "", nil
}

func (r *Research) ids(ctx context.Context, term string) ([]string, error) {
	raw, err := r.get(ctx, "/esearch.fcgi", url.Values{"db": {"pubmed"}, "term": {term}, "retmax": {fmt.Sprint(studiesFound)}, "retmode": {"json"}, "sort": {"relevance"}})
	if err != nil {
		return nil, err
	}
	var out struct {
		Result struct {
			IDs []string `json:"idlist"`
		} `json:"esearchresult"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("ответ PubMed: %w", err)
	}
	return out.Result.IDs, nil
}
