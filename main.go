package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode"
)

// ══════════════════════════════════════════════════════
// TOKENS
// ══════════════════════════════════════════════════════

type TT string

const (
	T_NUM   TT = "NUMBER"
	T_ID    TT = "IDENTIFIER"
	T_KW    TT = "KEYWORD"
	T_PLUS  TT = "PLUS"
	T_MINUS TT = "MINUS"
	T_MUL   TT = "MULTIPLY"
	T_DIV   TT = "DIVIDE"
	T_EQ    TT = "ASSIGN"
	T_LP    TT = "LPAREN"
	T_RP    TT = "RPAREN"
	T_SEMI  TT = "SEMICOLON"
	T_EOF   TT = "EOF"
)

type Token struct {
	Type   TT     `json:"type"`
	Value  string `json:"value"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
}

// ══════════════════════════════════════════════════════
// LEXER
// ══════════════════════════════════════════════════════

// Solo "convert" es keyword reservada que no puede ser variable.
// "days", "seconds", "result" son identificadores normales.
var reserved = map[string]bool{
	"convert": true,
}

type Lexer struct {
	src    []rune
	pos    int
	line   int
	col    int
	errors []string
}

func NewLexer(src string) *Lexer {
	return &Lexer{src: []rune(src), pos: 0, line: 1, col: 1}
}

func (l *Lexer) peek() rune {
	if l.pos >= len(l.src) {
		return 0
	}
	return l.src[l.pos]
}

func (l *Lexer) adv() rune {
	ch := l.src[l.pos]
	l.pos++
	if ch == '\n' {
		l.line++
		l.col = 1
	} else {
		l.col++
	}
	return ch
}

func (l *Lexer) Tokenize() ([]Token, []string) {
	var toks []Token
	for l.pos < len(l.src) {
		ch := l.peek()
		// whitespace
		if unicode.IsSpace(ch) {
			l.adv()
			continue
		}
		// line comment
		if ch == '/' && l.pos+1 < len(l.src) && l.src[l.pos+1] == '/' {
			for l.pos < len(l.src) && l.src[l.pos] != '\n' {
				l.adv()
			}
			continue
		}
		sl, sc := l.line, l.col
		// number
		if unicode.IsDigit(ch) || (ch == '.' && l.pos+1 < len(l.src) && unicode.IsDigit(l.src[l.pos+1])) {
			buf := ""
			for l.pos < len(l.src) && (unicode.IsDigit(l.peek()) || l.peek() == '.') {
				buf += string(l.adv())
			}
			toks = append(toks, Token{T_NUM, buf, sl, sc})
			continue
		}
		// identifier / keyword
		if unicode.IsLetter(ch) || ch == '_' {
			buf := ""
			for l.pos < len(l.src) && (unicode.IsLetter(l.peek()) || l.peek() == '_' || unicode.IsDigit(l.peek())) {
				buf += string(l.adv())
			}
			tt := T_ID
			if reserved[buf] {
				tt = T_KW
			}
			toks = append(toks, Token{tt, buf, sl, sc})
			continue
		}
		l.adv()
		switch ch {
		case '+':
			toks = append(toks, Token{T_PLUS, "+", sl, sc})
		case '-':
			toks = append(toks, Token{T_MINUS, "-", sl, sc})
		case '*':
			toks = append(toks, Token{T_MUL, "*", sl, sc})
		case '/':
			toks = append(toks, Token{T_DIV, "/", sl, sc})
		case '=':
			toks = append(toks, Token{T_EQ, "=", sl, sc})
		case '(':
			toks = append(toks, Token{T_LP, "(", sl, sc})
		case ')':
			toks = append(toks, Token{T_RP, ")", sl, sc})
		case ';':
			toks = append(toks, Token{T_SEMI, ";", sl, sc})
		default:
			l.errors = append(l.errors, fmt.Sprintf("Carácter desconocido '%c' en L%d:C%d", ch, sl, sc))
		}
	}
	toks = append(toks, Token{T_EOF, "EOF", l.line, l.col})
	return toks, l.errors
}

// ══════════════════════════════════════════════════════
// AST  — Children SIEMPRE es slice (nunca nil → nunca JSON null)
// ══════════════════════════════════════════════════════

type Node struct {
	Type     string  `json:"type"`
	Value    string  `json:"value"`
	Op       string  `json:"op,omitempty"`
	Line     int     `json:"line"`
	Children []*Node `json:"children"` // [] para hojas
}

func mkLeaf(typ, val string, line int) *Node {
	return &Node{Type: typ, Value: val, Line: line, Children: []*Node{}}
}

func mkNode(typ, val, op string, line int, kids ...*Node) *Node {
	ch := make([]*Node, len(kids))
	copy(ch, kids)
	return &Node{Type: typ, Value: val, Op: op, Line: line, Children: ch}
}

// ══════════════════════════════════════════════════════
// PARSER
// ══════════════════════════════════════════════════════

type Parser struct {
	toks   []Token
	pos    int
	errors []string
}

func NewParser(toks []Token) *Parser { return &Parser{toks: toks} }

func (p *Parser) cur() Token {
	if p.pos < len(p.toks) {
		return p.toks[p.pos]
	}
	return Token{T_EOF, "EOF", 0, 0}
}

// peek next token type
func (p *Parser) nextIs(tt TT) bool {
	if p.pos+1 < len(p.toks) {
		return p.toks[p.pos+1].Type == tt
	}
	return false
}

func (p *Parser) eat(tt TT) (Token, bool) {
	t := p.cur()
	if t.Type == tt {
		p.pos++
		return t, true
	}
	p.errors = append(p.errors, fmt.Sprintf(
		"Error sintáctico: esperaba '%s', encontró '%s'(\"%s\") en línea %d",
		tt, t.Type, t.Value, t.Line))
	return t, false
}

func (p *Parser) Parse() (*Node, []string) {
	stmts := make([]*Node, 0)
	for p.cur().Type != T_EOF {
		s := p.parseStmt()
		if s != nil {
			stmts = append(stmts, s)
		}
		// consume optional semicolon
		if p.cur().Type == T_SEMI {
			p.pos++
		}
	}
	return &Node{Type: "Program", Value: "Program", Line: 0, Children: stmts}, p.errors
}

// isAssignLHS returns true if current token is an identifier/keyword
// and the NEXT token is '='
func (p *Parser) isAssignLHS() bool {
	cur := p.cur()
	if cur.Type != T_ID && cur.Type != T_KW {
		return false
	}
	return p.nextIs(T_EQ)
}

func (p *Parser) parseStmt() *Node {
	if p.isAssignLHS() {
		idTok := p.cur()
		p.pos++ // consume identifier/keyword
		p.pos++ // consume '='
		rhs := p.parseExpr()
		return mkNode("Assignment", "=", "", idTok.Line,
			mkLeaf("Identifier", idTok.Value, idTok.Line),
			rhs,
		)
	}
	return p.parseExpr()
}

func (p *Parser) parseExpr() *Node {
	left := p.parseTerm()
	for p.cur().Type == T_PLUS || p.cur().Type == T_MINUS {
		op := p.cur().Value
		line := p.cur().Line
		p.pos++
		right := p.parseTerm()
		left = mkNode("BinaryOp", op, op, line, left, right)
	}
	return left
}

func (p *Parser) parseTerm() *Node {
	left := p.parseFactor()
	for p.cur().Type == T_MUL || p.cur().Type == T_DIV {
		op := p.cur().Value
		line := p.cur().Line
		p.pos++
		right := p.parseFactor()
		left = mkNode("BinaryOp", op, op, line, left, right)
	}
	return left
}

func (p *Parser) parseFactor() *Node {
	t := p.cur()
	switch {
	case t.Type == T_NUM:
		p.pos++
		return mkLeaf("Number", t.Value, t.Line)

	case t.Type == T_ID:
		p.pos++
		return mkLeaf("Identifier", t.Value, t.Line)

	// convert(...) call
	case t.Type == T_KW && t.Value == "convert":
		p.pos++
		p.eat(T_LP)
		arg := p.parseExpr()
		p.eat(T_RP)
		return mkNode("ConvertExpr", "convert", "", t.Line, arg)

	// keyword used as value (days, seconds, etc.)
	case t.Type == T_KW:
		p.pos++
		return mkLeaf("Identifier", t.Value, t.Line)

	case t.Type == T_LP:
		p.pos++
		e := p.parseExpr()
		p.eat(T_RP)
		return e

	case t.Type == T_MINUS:
		p.pos++
		f := p.parseFactor()
		return mkNode("BinaryOp", "*", "*", t.Line,
			mkLeaf("Number", "-1", t.Line), f)
	}

	p.errors = append(p.errors, fmt.Sprintf(
		"Error sintáctico: token inesperado '%s'(\"%s\") en línea %d",
		t.Type, t.Value, t.Line))
	p.pos++
	return mkLeaf("Number", "0", t.Line)
}

// ══════════════════════════════════════════════════════
// SEMÁNTICO
// ══════════════════════════════════════════════════════

type Semantic struct {
	declared map[string]bool
	errors   []string
}

func NewSemantic() *Semantic {
	return &Semantic{declared: map[string]bool{
		"days": true, "seconds": true, "result": true,
	}}
}

func (s *Semantic) Analyze(n *Node) []string {
	s.visit(n)
	return s.errors
}

func (s *Semantic) visit(n *Node) {
	if n == nil {
		return
	}
	switch n.Type {
	case "Program":
		for _, c := range n.Children {
			s.visit(c)
		}
	case "Assignment":
		// declare LHS, then check RHS
		s.declared[n.Children[0].Value] = true
		s.visit(n.Children[1])
	case "Identifier":
		if n.Value != "convert" && !s.declared[n.Value] {
			s.errors = append(s.errors, fmt.Sprintf(
				"Error semántico: '%s' usada sin declarar (línea %d)", n.Value, n.Line))
		}
	default:
		for _, c := range n.Children {
			s.visit(c)
		}
	}
}

// ══════════════════════════════════════════════════════
// TAC  (Código de 3 Direcciones)
// ══════════════════════════════════════════════════════

type TAC struct {
	Result string `json:"result"`
	Arg1   string `json:"arg1"`
	Op     string `json:"op"`
	Arg2   string `json:"arg2"`
	Note   string `json:"note"`
}

type TACGen struct {
	out []TAC
	tmp int
}

func (g *TACGen) t() string { g.tmp++; return fmt.Sprintf("t%d", g.tmp) }
func (g *TACGen) emit(r, a1, op, a2 string) {
	g.out = append(g.out, TAC{Result: r, Arg1: a1, Op: op, Arg2: a2})
}

func (g *TACGen) Gen(n *Node) []TAC {
	g.gen(n)
	return g.out
}

func (g *TACGen) gen(n *Node) string {
	if n == nil {
		return ""
	}
	switch n.Type {
	case "Program":
		for _, c := range n.Children {
			g.gen(c)
		}
		return ""
	case "Number":
		return n.Value
	case "Identifier":
		return n.Value
	case "Assignment":
		rhs := g.gen(n.Children[1])
		g.emit(n.Children[0].Value, rhs, "=", "")
		return n.Children[0].Value
	case "BinaryOp":
		l := g.gen(n.Children[0])
		r := g.gen(n.Children[1])
		tmp := g.t()
		g.emit(tmp, l, n.Op, r)
		return tmp
	case "ConvertExpr":
		// days × 24 × 60 × 60
		arg := g.gen(n.Children[0])
		t1, t2, t3 := g.t(), g.t(), g.t()
		g.emit(t1, arg, "*", "24")
		g.emit(t2, t1, "*", "60")
		g.emit(t3, t2, "*", "60")
		return t3
	}
	return ""
}

// ══════════════════════════════════════════════════════
// OPTIMIZACIÓN  (constant folding + propagación + dead code)
// ══════════════════════════════════════════════════════

func optimize(instrs []TAC) []TAC {
	consts := map[string]float64{}
	copies := map[string]string{}
	var out []TAC

	resolve := func(s string) string {
		if v, ok := copies[s]; ok {
			return v
		}
		return s
	}

	for _, ins := range instrs {
		ins.Arg1 = resolve(ins.Arg1)
		ins.Arg2 = resolve(ins.Arg2)

		// simple copy / constant assignment
		if ins.Op == "=" && ins.Arg2 == "" {
			if v, err := strconv.ParseFloat(ins.Arg1, 64); err == nil {
				consts[ins.Result] = v
			} else if cv, ok := consts[ins.Arg1]; ok {
				consts[ins.Result] = cv
				ins.Arg1 = fmt.Sprintf("%g", cv)
				ins.Note = "⚡ prop"
			} else {
				copies[ins.Result] = ins.Arg1
			}
			out = append(out, ins)
			continue
		}

		// resolve operands from known constants
		a1 := ins.Arg1
		a2 := ins.Arg2
		if v, ok := consts[ins.Arg1]; ok {
			a1 = fmt.Sprintf("%g", v)
		}
		if v, ok := consts[ins.Arg2]; ok {
			a2 = fmt.Sprintf("%g", v)
		}

		v1, e1 := strconv.ParseFloat(a1, 64)
		v2, e2 := strconv.ParseFloat(a2, 64)

		if e1 == nil && e2 == nil {
			var r float64
			switch ins.Op {
			case "+":
				r = v1 + v2
			case "-":
				r = v1 - v2
			case "*":
				r = v1 * v2
			case "/":
				if v2 == 0 {
					out = append(out, ins)
					continue
				}
				r = v1 / v2
			}
			consts[ins.Result] = r
			out = append(out, TAC{
				Result: ins.Result,
				Arg1:   fmt.Sprintf("%g", r),
				Op:     "=",
				Arg2:   "",
				Note:   "⚡ folding",
			})
		} else {
			ins.Arg1 = a1
			ins.Arg2 = a2
			out = append(out, ins)
		}
	}

	// dead-code: temporales nunca usados como operando
	used := map[string]bool{}
	for _, ins := range out {
		if ins.Arg1 != "" {
			used[ins.Arg1] = true
		}
		if ins.Arg2 != "" {
			used[ins.Arg2] = true
		}
	}
	for i := range out {
		if strings.HasPrefix(out[i].Result, "t") && !used[out[i].Result] {
			out[i].Note += " ✂ muerto"
		}
	}
	return out
}

// ══════════════════════════════════════════════════════
// HTTP
// ══════════════════════════════════════════════════════

type Result struct {
	Tokens      []Token  `json:"tokens"`
	LexErrors   []string `json:"lexErrors"`
	AST         *Node    `json:"ast"`
	ParseErrors []string `json:"parseErrors"`
	SemErrors   []string `json:"semanticErrors"`
	TAC         []TAC    `json:"tac"`
	TACOpt      []TAC    `json:"tacOptimized"`
}

func handler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
	if r.Method == "OPTIONS" {
		w.WriteHeader(200)
		return
	}
	var body struct {
		Source string `json:"source"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "bad request", 400)
		return
	}

	toks, lexErr := NewLexer(body.Source).Tokenize()
	ast, parseErr := NewParser(toks).Parse()
	semErr := NewSemantic().Analyze(ast)
	tac := (&TACGen{}).Gen(ast)
	tacOpt := optimize(tac)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(Result{
		Tokens:      toks,
		LexErrors:   lexErr,
		AST:         ast,
		ParseErrors: parseErr,
		SemErrors:   semErr,
		TAC:         tac,
		TACOpt:      tacOpt,
	})
}

func main() {
	http.HandleFunc("/compile", handler)
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "index.html")
	})
	fmt.Println("🚀 Servidor corriendo en http://localhost:8080")
	http.ListenAndServe(":8080", nil)
}
