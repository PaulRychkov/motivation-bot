package portion

import (
	"regexp"
	"strings"
)

type containerState int

const (
	topValue containerState = iota
	topDone
	objKey
	objColon
	objValue
	objAfter
	arrValue
	arrAfter
)

type repairer struct {
	src      []rune
	pos      int
	out      []rune
	states   []containerState
	closers  []rune
	keyStart int
	changed  bool
}

var numberLiteralRe = regexp.MustCompile(`^[-+]?(?:\d+\.?\d*|\.\d+)(?:[eE][-+]?\d+)?$`)

var literalMap = map[string]string{
	"true": "true", "false": "false", "null": "null", "none": "null", "nil": "null", "nan": "null", "undefined": "null",
	"infinity": "null", "-infinity": "null",
}

func repairJSON(text string) (string, bool) {
	r := &repairer{src: []rune(text), states: []containerState{topValue}, keyStart: -1}
	r.run()
	r.finish()
	repaired := string(r.out)
	return repaired, r.changed || repaired != text
}

func (r *repairer) state() containerState { return r.states[len(r.states)-1] }

func (r *repairer) setState(s containerState) { r.states[len(r.states)-1] = s }

func (r *repairer) emit(s string) { r.out = append(r.out, []rune(s)...) }

func (r *repairer) peek(offset int) rune {
	if r.pos+offset < len(r.src) {
		return r.src[r.pos+offset]
	}
	return 0
}

func (r *repairer) run() {
	for r.pos < len(r.src) {
		c := r.src[r.pos]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			r.pos++
		case c == '/' && r.peek(1) == '/':
			r.skipLine()
		case c == '/' && r.peek(1) == '*':
			r.skipBlock()
		case c == '{':
			r.open('{', '}', objKey)
		case c == '[':
			r.open('[', ']', arrValue)
		case c == '}' || c == ']':
			r.close()
		case c == ',':
			r.comma()
		case c == ':':
			r.colon()
		case c == '"' || c == '\'':
			r.stringToken()
		case isWordRune(c):
			r.wordToken()
		default:
			r.pos++
			r.changed = true
		}
		if r.state() == topDone && len(r.states) == 1 {
			return
		}
	}
}

func isWordRune(c rune) bool {
	return c == '_' || c == '-' || c == '+' || c == '.' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c > 127
}

func (r *repairer) skipLine() {
	for r.pos < len(r.src) && r.src[r.pos] != '\n' {
		r.pos++
	}
	r.changed = true
}

func (r *repairer) skipBlock() {
	r.pos += 2
	for r.pos < len(r.src) && !(r.src[r.pos] == '*' && r.peek(1) == '/') {
		r.pos++
	}
	r.pos = min(r.pos+2, len(r.src))
	r.changed = true
}

func (r *repairer) beginValue() {
	switch r.state() {
	case objAfter:
		r.emit(",")
		r.setState(objKey)
		r.changed = true
	case arrAfter:
		r.emit(",")
		r.setState(arrValue)
		r.changed = true
	}
}

func (r *repairer) valueDone() {
	switch r.state() {
	case objValue:
		r.setState(objAfter)
	case arrValue:
		r.setState(arrAfter)
	case topValue:
		r.setState(topDone)
	}
}

func (r *repairer) open(opener, closer rune, inner containerState) {
	r.beginValue()
	if r.state() == objKey {
		r.emit("\"\":")
		r.setState(objValue)
		r.changed = true
	}
	r.emit(string(opener))
	r.closers = append(r.closers, closer)
	r.states = append(r.states, inner)
	r.pos++
}

func (r *repairer) trimTrailingComma() {
	i := len(r.out) - 1
	for i >= 0 && (r.out[i] == ' ' || r.out[i] == '\n' || r.out[i] == '\t') {
		i--
	}
	if i >= 0 && r.out[i] == ',' {
		r.out = append(r.out[:i], r.out[i+1:]...)
		r.changed = true
	}
}

func (r *repairer) close() {
	r.pos++
	if len(r.states) == 1 {
		r.changed = true
		return
	}
	r.completeDangling()
	r.trimTrailingComma()
	closer := r.closers[len(r.closers)-1]
	r.emit(string(closer))
	r.closers = r.closers[:len(r.closers)-1]
	r.states = r.states[:len(r.states)-1]
	r.valueDone()
}

func (r *repairer) completeDangling() {
	switch r.state() {
	case objColon:
		if r.keyStart >= 0 && r.keyStart <= len(r.out) {
			r.out = r.out[:r.keyStart]
		}
		r.changed = true
	case objValue:
		r.emit("null")
		r.changed = true
	}
}

func (r *repairer) comma() {
	r.pos++
	switch r.state() {
	case objAfter:
		r.emit(",")
		r.setState(objKey)
	case arrAfter:
		r.emit(",")
		r.setState(arrValue)
	default:
		r.changed = true
	}
}

func (r *repairer) colon() {
	r.pos++
	if r.state() == objColon {
		r.emit(":")
		r.setState(objValue)
		return
	}
	r.changed = true
}

func (r *repairer) stringToken() {
	quote := r.src[r.pos]
	if quote == '\'' {
		r.changed = true
	}
	r.pos++
	var body []rune
	for r.pos < len(r.src) {
		c := r.src[r.pos]
		if c == '\\' && r.pos+1 < len(r.src) {
			next := r.src[r.pos+1]
			r.pos += 2
			if next == '\'' {
				body = append(body, '\'')
				continue
			}
			body = append(body, '\\', next)
			continue
		}
		if c == quote {
			r.pos++
			r.finishString(body)
			return
		}
		switch {
		case c == '"':
			body = append(body, '\\', '"')
		case c == '\n':
			body = append(body, '\\', 'n')
			r.changed = true
		case c == '\r' || c == '\t':
			body = append(body, ' ')
			r.changed = true
		default:
			body = append(body, c)
		}
		r.pos++
	}
	r.changed = true
	r.finishString(body)
}

func (r *repairer) finishString(body []rune) {
	if r.state() == objAfter || r.state() == arrAfter {
		r.beginValue()
	}
	quoted := "\"" + string(body) + "\""
	if r.state() == objKey {
		r.keyStart = len(r.out)
		r.emit(quoted)
		r.setState(objColon)
		return
	}
	r.emit(quoted)
	r.valueDone()
}

func (r *repairer) wordToken() {
	start := r.pos
	for r.pos < len(r.src) && isWordRune(r.src[r.pos]) {
		r.pos++
	}
	word := string(r.src[start:r.pos])
	if r.state() == objAfter || r.state() == arrAfter {
		r.beginValue()
	}
	if r.state() == objKey {
		r.keyStart = len(r.out)
		r.emit("\"" + word + "\"")
		r.setState(objColon)
		r.changed = true
		return
	}
	switch lit, ok := literalMap[strings.ToLower(word)]; {
	case numberLiteralRe.MatchString(strings.TrimPrefix(word, "+")):
		r.emit(normalizeNumber(strings.TrimPrefix(word, "+")))
	case ok:
		r.emit(lit)
		if lit != word {
			r.changed = true
		}
	default:
		r.emit("\"" + word + "\"")
		r.changed = true
	}
	r.valueDone()
}

func normalizeNumber(word string) string {
	if strings.HasPrefix(word, ".") {
		return "0" + word
	}
	if strings.HasPrefix(word, "-.") {
		return "-0" + word[1:]
	}
	return strings.TrimSuffix(word, ".")
}

func (r *repairer) finish() {
	for len(r.states) > 1 {
		r.completeDangling()
		r.trimTrailingComma()
		r.emit(string(r.closers[len(r.closers)-1]))
		r.closers = r.closers[:len(r.closers)-1]
		r.states = r.states[:len(r.states)-1]
		r.changed = true
		r.valueDone()
	}
}
