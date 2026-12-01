package scriptevent

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

// pureGuardQueries lists the side-effect-free Yarn query functions whose values
// depend strictly on the authoritative CharacterScriptState and WorldFacts.
// random_integer is intentionally excluded because it is non-deterministic.
var pureGuardQueries = map[string]bool{
	"play_mode":             true,
	"opening_completed":     true,
	"game_day":              true,
	"game_minute":           true,
	"native_story_step":     true,
	"native_value":          true,
	"flag_set":              true,
	"progress_value":        true,
	"has_item":              true,
	"yen":                   true,
	"actor_present":         true,
	"actor_state":           true,
	"in_scene":              true,
	"game_hour":             true,
	"game_date_on_or_after": true,
	"actor_in_bounds":       true,
	"object_exists":         true,
	"activity_result":       true,
	"challenge_result":      true,
	"combat_result":         true,
}

type guardExpr interface {
	eval(state *eventState) (scriptruntime.Value, error)
}

type guardCacheKey struct {
	versionID int64
	entryNode string
}

// evaluateLeadingPassGuards returns true only when sourceText's entryNode begins
// with a pure, side-effect-free `<<if <cond>>> <<pass_trigger>> <<endif>>`
// guard that provably evaluates to true under state and facts. Any unknown
// syntax, unsupported function, or query error returns false so the full Yarn
// runtime executes and produces authoritative diagnostics or effects.
func evaluateLeadingPassGuards(guards []guardExpr, state store.CharacterScriptState, facts WorldFacts) bool {
	if len(guards) == 0 {
		return false
	}
	evalState := eventState{
		CharacterScriptState: state,
		facts:                facts,
	}
	for _, guard := range guards {
		value, err := guard.eval(&evalState)
		if err != nil {
			return false
		}
		matched, ok := guardBool(value)
		if !ok {
			return false
		}
		if matched {
			return true
		}
	}
	return false
}

// parseLeadingPassGuards extracts all leading pure `<<if <cond>>> <<pass_trigger>> <<endif>>`
// guards from entryNode in a Yarn document. It stops at the first non-guard
// statement, `<<elseif>>`/`<<else>>`, or unparseable expression so previously
// parsed leading guards remain sound top-to-bottom.
func parseLeadingPassGuards(sourceText, entryNode string) []guardExpr {
	body, found := extractYarnNodeBody(sourceText, entryNode)
	if !found {
		return nil
	}
	lines := strings.Split(body, "\n")
	var guards []guardExpr
	nextNonEmpty := func(index int) int {
		for index < len(lines) {
			trimmed := stripYarnLineComment(lines[index])
			if trimmed != "" {
				return index
			}
			index++
		}
		return len(lines)
	}
	for i := nextNonEmpty(0); i < len(lines); {
		line := stripYarnLineComment(lines[i])
		condText, ok := parseIfCommandLine(line)
		if !ok {
			break
		}
		j := nextNonEmpty(i + 1)
		if j >= len(lines) || stripYarnLineComment(lines[j]) != "<<pass_trigger>>" {
			break
		}
		k := nextNonEmpty(j + 1)
		if k >= len(lines) || stripYarnLineComment(lines[k]) != "<<endif>>" {
			break
		}
		expr, err := parseGuardExpr(condText)
		if err != nil {
			break
		}
		guards = append(guards, expr)
		i = nextNonEmpty(k + 1)
	}
	return guards
}

func extractYarnNodeBody(sourceText, entryNode string) (string, bool) {
	entryNode = strings.TrimSpace(entryNode)
	if sourceText == "" || entryNode == "" {
		return "", false
	}
	normalized := strings.ReplaceAll(sourceText, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	inHeader := true
	matchedTitle := false
	bodyStart := -1
	for i, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if inHeader {
			if trimmed == "---" {
				inHeader = false
				bodyStart = i + 1
				continue
			}
			if strings.HasPrefix(trimmed, "title:") {
				title := strings.TrimSpace(strings.TrimPrefix(trimmed, "title:"))
				matchedTitle = (title == entryNode)
			}
		} else if trimmed == "===" {
			if matchedTitle && bodyStart >= 0 {
				return strings.Join(lines[bodyStart:i], "\n"), true
			}
			inHeader = true
			matchedTitle = false
			bodyStart = -1
		}
	}
	return "", false
}

func stripYarnLineComment(line string) string {
	inString := false
	escaped := false
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if inString {
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inString = false
			}
			continue
		}
		if ch == '"' {
			inString = true
			continue
		}
		if ch == '/' && i+1 < len(line) && line[i+1] == '/' {
			return strings.TrimSpace(line[:i])
		}
	}
	return strings.TrimSpace(line)
}

func parseIfCommandLine(line string) (string, bool) {
	if !strings.HasPrefix(line, "<<if ") && !strings.HasPrefix(line, "<<if\t") && !strings.HasPrefix(line, "<<if(") {
		return "", false
	}
	if !strings.HasSuffix(line, ">>") {
		return "", false
	}
	inner := strings.TrimSpace(line[len("<<if") : len(line)-len(">>")])
	if inner == "" || strings.Contains(inner, "<<") || strings.Contains(inner, ">>") {
		return "", false
	}
	return inner, true
}

// --- Lexer & recursive-descent parser for Yarn guard expressions ---

type guardTokenKind int

const (
	tokEOF guardTokenKind = iota
	tokIdent
	tokString
	tokNumber
	tokLParen
	tokRParen
	tokComma
	tokNot
	tokAnd
	tokOr
	tokEq
	tokNeq
	tokLt
	tokLte
	tokGt
	tokGte
	tokPlus
	tokMinus
)

type guardToken struct {
	kind guardTokenKind
	text string
}

func lexGuardExpr(input string) ([]guardToken, error) {
	var tokens []guardToken
	i := 0
	for i < len(input) {
		ch := input[i]
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' {
			i++
			continue
		}
		switch ch {
		case '(':
			tokens = append(tokens, guardToken{kind: tokLParen, text: "("})
			i++
		case ')':
			tokens = append(tokens, guardToken{kind: tokRParen, text: ")"})
			i++
		case ',':
			tokens = append(tokens, guardToken{kind: tokComma, text: ","})
			i++
		case '+':
			tokens = append(tokens, guardToken{kind: tokPlus, text: "+"})
			i++
		case '-':
			tokens = append(tokens, guardToken{kind: tokMinus, text: "-"})
			i++
		case '!':
			if i+1 < len(input) && input[i+1] == '=' {
				tokens = append(tokens, guardToken{kind: tokNeq, text: "!="})
				i += 2
			} else {
				tokens = append(tokens, guardToken{kind: tokNot, text: "!"})
				i++
			}
		case '=':
			if i+1 < len(input) && input[i+1] == '=' {
				tokens = append(tokens, guardToken{kind: tokEq, text: "=="})
				i += 2
			} else {
				return nil, fmt.Errorf("unexpected '='")
			}
		case '&':
			if i+1 < len(input) && input[i+1] == '&' {
				tokens = append(tokens, guardToken{kind: tokAnd, text: "&&"})
				i += 2
			} else {
				return nil, fmt.Errorf("unexpected '&'")
			}
		case '|':
			if i+1 < len(input) && input[i+1] == '|' {
				tokens = append(tokens, guardToken{kind: tokOr, text: "||"})
				i += 2
			} else {
				return nil, fmt.Errorf("unexpected '|'")
			}
		case '<':
			if i+1 < len(input) && input[i+1] == '=' {
				tokens = append(tokens, guardToken{kind: tokLte, text: "<="})
				i += 2
			} else {
				tokens = append(tokens, guardToken{kind: tokLt, text: "<"})
				i++
			}
		case '>':
			if i+1 < len(input) && input[i+1] == '=' {
				tokens = append(tokens, guardToken{kind: tokGte, text: ">="})
				i += 2
			} else {
				tokens = append(tokens, guardToken{kind: tokGt, text: ">"})
				i++
			}
		case '"':
			i++
			var sb strings.Builder
			closed := false
			for i < len(input) {
				if input[i] == '\\' {
					if i+1 >= len(input) {
						return nil, errors.New("unterminated escape")
					}
					i++
					switch input[i] {
					case '"', '\\':
						sb.WriteByte(input[i])
					case 'n':
						sb.WriteByte('\n')
					case 't':
						sb.WriteByte('\t')
					default:
						return nil, fmt.Errorf("unsupported escape \\%c", input[i])
					}
					i++
					continue
				}
				if input[i] == '"' {
					i++
					closed = true
					break
				}
				sb.WriteByte(input[i])
				i++
			}
			if !closed {
				return nil, errors.New("unterminated string")
			}
			tokens = append(tokens, guardToken{kind: tokString, text: sb.String()})
		default:
			if ch >= '0' && ch <= '9' {
				start := i
				for i < len(input) && input[i] >= '0' && input[i] <= '9' {
					i++
				}
				if i < len(input) && input[i] == '.' {
					i++
					if i >= len(input) || input[i] < '0' || input[i] > '9' {
						return nil, errors.New("invalid number")
					}
					for i < len(input) && input[i] >= '0' && input[i] <= '9' {
						i++
					}
				}
				tokens = append(tokens, guardToken{kind: tokNumber, text: input[start:i]})
				continue
			}
			if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_' {
				start := i
				for i < len(input) && ((input[i] >= 'a' && input[i] <= 'z') || (input[i] >= 'A' && input[i] <= 'Z') || (input[i] >= '0' && input[i] <= '9') || input[i] == '_') {
					i++
				}
				word := input[start:i]
				switch word {
				case "and":
					tokens = append(tokens, guardToken{kind: tokAnd, text: word})
				case "or":
					tokens = append(tokens, guardToken{kind: tokOr, text: word})
				case "not":
					tokens = append(tokens, guardToken{kind: tokNot, text: word})
				case "is", "eq":
					tokens = append(tokens, guardToken{kind: tokEq, text: word})
				case "neq":
					tokens = append(tokens, guardToken{kind: tokNeq, text: word})
				case "lt":
					tokens = append(tokens, guardToken{kind: tokLt, text: word})
				case "lte":
					tokens = append(tokens, guardToken{kind: tokLte, text: word})
				case "gt":
					tokens = append(tokens, guardToken{kind: tokGt, text: word})
				case "gte":
					tokens = append(tokens, guardToken{kind: tokGte, text: word})
				default:
					tokens = append(tokens, guardToken{kind: tokIdent, text: word})
				}
				continue
			}
			return nil, fmt.Errorf("unexpected character %q", ch)
		}
	}
	tokens = append(tokens, guardToken{kind: tokEOF})
	return tokens, nil
}

type guardParser struct {
	tokens []guardToken
	pos    int
}

func parseGuardExpr(input string) (guardExpr, error) {
	tokens, err := lexGuardExpr(input)
	if err != nil {
		return nil, err
	}
	p := &guardParser{tokens: tokens}
	expr, err := p.parseOr()
	if err != nil {
		return nil, err
	}
	if p.peek().kind != tokEOF {
		return nil, fmt.Errorf("unexpected token %q", p.peek().text)
	}
	return expr, nil
}

func (p *guardParser) peek() guardToken {
	return p.tokens[p.pos]
}

func (p *guardParser) next() guardToken {
	tok := p.tokens[p.pos]
	if p.pos < len(p.tokens)-1 {
		p.pos++
	}
	return tok
}

func (p *guardParser) parseOr() (guardExpr, error) {
	left, err := p.parseAnd()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == tokOr {
		p.next()
		right, err := p.parseAnd()
		if err != nil {
			return nil, err
		}
		left = guardBinaryExpr{op: tokOr, left: left, right: right}
	}
	return left, nil
}

func (p *guardParser) parseAnd() (guardExpr, error) {
	left, err := p.parseEquality()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == tokAnd {
		p.next()
		right, err := p.parseEquality()
		if err != nil {
			return nil, err
		}
		left = guardBinaryExpr{op: tokAnd, left: left, right: right}
	}
	return left, nil
}

func (p *guardParser) parseEquality() (guardExpr, error) {
	left, err := p.parseComparison()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == tokEq || p.peek().kind == tokNeq {
		op := p.next().kind
		right, err := p.parseComparison()
		if err != nil {
			return nil, err
		}
		left = guardBinaryExpr{op: op, left: left, right: right}
	}
	return left, nil
}

func (p *guardParser) parseComparison() (guardExpr, error) {
	left, err := p.parseAdditive()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == tokLt || p.peek().kind == tokLte || p.peek().kind == tokGt || p.peek().kind == tokGte {
		op := p.next().kind
		right, err := p.parseAdditive()
		if err != nil {
			return nil, err
		}
		left = guardBinaryExpr{op: op, left: left, right: right}
	}
	return left, nil
}

func (p *guardParser) parseAdditive() (guardExpr, error) {
	left, err := p.parseUnary()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == tokPlus || p.peek().kind == tokMinus {
		op := p.next().kind
		right, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		left = guardBinaryExpr{op: op, left: left, right: right}
	}
	return left, nil
}

func (p *guardParser) parseUnary() (guardExpr, error) {
	if p.peek().kind == tokNot || p.peek().kind == tokMinus {
		op := p.next().kind
		operand, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		return guardUnaryExpr{op: op, operand: operand}, nil
	}
	return p.parsePrimary()
}

func (p *guardParser) parsePrimary() (guardExpr, error) {
	tok := p.peek()
	switch tok.kind {
	case tokLParen:
		p.next()
		expr, err := p.parseOr()
		if err != nil {
			return nil, err
		}
		if p.peek().kind != tokRParen {
			return nil, errors.New("expected ')'")
		}
		p.next()
		return expr, nil
	case tokString:
		p.next()
		return guardLiteralExpr{value: scriptruntime.Value{Type: "string", Value: tok.text}}, nil
	case tokNumber:
		p.next()
		n, err := strconv.ParseFloat(tok.text, 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			return nil, fmt.Errorf("invalid number %q", tok.text)
		}
		return guardLiteralExpr{value: numberValue(n)}, nil
	case tokIdent:
		p.next()
		if tok.text == "true" {
			return guardLiteralExpr{value: boolValue(true)}, nil
		}
		if tok.text == "false" {
			return guardLiteralExpr{value: boolValue(false)}, nil
		}
		if p.peek().kind != tokLParen {
			return nil, fmt.Errorf("unsupported identifier %q", tok.text)
		}
		if !pureGuardQueries[tok.text] {
			return nil, fmt.Errorf("unsupported query %q", tok.text)
		}
		p.next() // consume '('
		var args []guardExpr
		if p.peek().kind != tokRParen {
			for {
				arg, err := p.parseOr()
				if err != nil {
					return nil, err
				}
				args = append(args, arg)
				if p.peek().kind == tokComma {
					p.next()
					continue
				}
				break
			}
		}
		if p.peek().kind != tokRParen {
			return nil, errors.New("expected ')' after call arguments")
		}
		p.next()
		return guardCallExpr{name: tok.text, args: args}, nil
	default:
		return nil, fmt.Errorf("unexpected token %q", tok.text)
	}
}

// --- AST evaluation ---

type guardLiteralExpr struct {
	value scriptruntime.Value
}

func (e guardLiteralExpr) eval(_ *eventState) (scriptruntime.Value, error) {
	return e.value, nil
}

type guardUnaryExpr struct {
	op      guardTokenKind
	operand guardExpr
}

func (e guardUnaryExpr) eval(state *eventState) (scriptruntime.Value, error) {
	val, err := e.operand.eval(state)
	if err != nil {
		return scriptruntime.Value{}, err
	}
	switch e.op {
	case tokNot:
		b, ok := guardBool(val)
		if !ok {
			return scriptruntime.Value{}, errors.New("logical not requires boolean")
		}
		return boolValue(!b), nil
	case tokMinus:
		n, ok := guardNumber(val)
		if !ok {
			return scriptruntime.Value{}, errors.New("unary minus requires number")
		}
		return numberValue(float64(-float32(n))), nil
	default:
		return scriptruntime.Value{}, errors.New("unsupported unary op")
	}
}

type guardBinaryExpr struct {
	op    guardTokenKind
	left  guardExpr
	right guardExpr
}

func (e guardBinaryExpr) eval(state *eventState) (scriptruntime.Value, error) {
	// Short-circuit logical operators just like Yarn VM.
	if e.op == tokOr || e.op == tokAnd {
		lv, err := e.left.eval(state)
		if err != nil {
			return scriptruntime.Value{}, err
		}
		lb, ok := guardBool(lv)
		if !ok {
			return scriptruntime.Value{}, errors.New("logical op requires boolean")
		}
		if e.op == tokOr && lb {
			return boolValue(true), nil
		}
		if e.op == tokAnd && !lb {
			return boolValue(false), nil
		}
		rv, err := e.right.eval(state)
		if err != nil {
			return scriptruntime.Value{}, err
		}
		rb, ok := guardBool(rv)
		if !ok {
			return scriptruntime.Value{}, errors.New("logical op requires boolean")
		}
		return boolValue(rb), nil
	}

	lv, err := e.left.eval(state)
	if err != nil {
		return scriptruntime.Value{}, err
	}
	rv, err := e.right.eval(state)
	if err != nil {
		return scriptruntime.Value{}, err
	}

	switch e.op {
	case tokEq, tokNeq:
		if lv.Type != rv.Type {
			return scriptruntime.Value{}, fmt.Errorf("type mismatch in equality: %s vs %s", lv.Type, rv.Type)
		}
		var equal bool
		switch lv.Type {
		case "string":
			equal = lv.Value == rv.Value
		case "bool":
			lb, ok1 := guardBool(lv)
			rb, ok2 := guardBool(rv)
			if !ok1 || !ok2 {
				return scriptruntime.Value{}, errors.New("invalid bool equality")
			}
			equal = lb == rb
		case "number":
			ln, ok1 := guardNumber(lv)
			rn, ok2 := guardNumber(rv)
			if !ok1 || !ok2 {
				return scriptruntime.Value{}, errors.New("invalid number equality")
			}
			equal = float32(ln) == float32(rn)
		default:
			return scriptruntime.Value{}, fmt.Errorf("unsupported equality type %q", lv.Type)
		}
		if e.op == tokNeq {
			equal = !equal
		}
		return boolValue(equal), nil
	case tokLt, tokLte, tokGt, tokGte:
		ln, ok1 := guardNumber(lv)
		rn, ok2 := guardNumber(rv)
		if !ok1 || !ok2 {
			return scriptruntime.Value{}, errors.New("comparison requires numbers")
		}
		lf, rf := float32(ln), float32(rn)
		switch e.op {
		case tokLt:
			return boolValue(lf < rf), nil
		case tokLte:
			return boolValue(lf <= rf), nil
		case tokGt:
			return boolValue(lf > rf), nil
		case tokGte:
			return boolValue(lf >= rf), nil
		}
	case tokPlus, tokMinus:
		ln, ok1 := guardNumber(lv)
		rn, ok2 := guardNumber(rv)
		if !ok1 || !ok2 {
			return scriptruntime.Value{}, errors.New("arithmetic requires numbers")
		}
		if e.op == tokPlus {
			return numberValue(float64(float32(ln) + float32(rn))), nil
		}
		return numberValue(float64(float32(ln) - float32(rn))), nil
	}
	return scriptruntime.Value{}, errors.New("unsupported binary op")
}

type guardCallExpr struct {
	name string
	args []guardExpr
}

func (e guardCallExpr) eval(state *eventState) (scriptruntime.Value, error) {
	arguments := make([]scriptcontent.CompiledArgument, len(e.args))
	for i, argExpr := range e.args {
		val, err := argExpr.eval(state)
		if err != nil {
			return scriptruntime.Value{}, err
		}
		arg, err := valueToArgument(val)
		if err != nil {
			return scriptruntime.Value{}, err
		}
		arguments[i] = arg
	}
	return state.resolveQuery(scriptruntime.Event{
		Type:      "query",
		Name:      e.name,
		Arguments: arguments,
	})
}

func valueToArgument(val scriptruntime.Value) (scriptcontent.CompiledArgument, error) {
	switch val.Type {
	case "string", "number", "bool":
		v := val.Value
		return scriptcontent.CompiledArgument{Type: val.Type, Value: &v}, nil
	default:
		return scriptcontent.CompiledArgument{}, fmt.Errorf("unsupported argument type %q", val.Type)
	}
}

func guardBool(v scriptruntime.Value) (bool, bool) {
	if v.Type != "bool" {
		return false, false
	}
	b, err := strconv.ParseBool(v.Value)
	return b, err == nil
}

func guardNumber(v scriptruntime.Value) (float64, bool) {
	if v.Type != "number" {
		return 0, false
	}
	n, err := strconv.ParseFloat(v.Value, 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return 0, false
	}
	return n, true
}
