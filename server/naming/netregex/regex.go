// Package netregex is a small backtracking regular-expression engine that
// implements the subset of .NET System.Text.RegularExpressions syntax used by
// Jellyfin (Emby.Naming and friends): lookahead (?= ?!), lookbehind (?<= ?<!),
// atomic groups (?>), named groups (?<name>) with .NET group numbering
// (unnamed groups first, then named groups), lazy quantifiers, .NET character
// classes (a leading ']' is literal), \d \w \s \b with Unicode semantics, and
// RegexOptions.IgnoreCase.
//
// Go's regexp (RE2) has no lookaround, so the upstream patterns run on this
// engine unchanged and are proven by the upstream unit tests.
package netregex

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"unicode"
)

type opcode uint8

const (
	opLit opcode = iota
	opAny
	opClass
	opBegin
	opEnd
	opWordB
	opNotWordB
	opConcat
	opAlt
	opCap
	opRepeat
	opLook
	opAtomic
	opEmpty
	opBackref
)

type node struct {
	op     opcode
	r      rune
	cls    *charClass
	subs   []*node
	min    int
	max    int // -1 = unbounded
	lazy   bool
	cap    int    // capture number (after fixup)
	name   string // named capture
	neg    bool
	behind bool
}

type classRange struct{ lo, hi rune }

type charClass struct {
	neg    bool
	ranges []classRange
	preds  []func(rune) bool // \d \w \s and negations
}

func (c *charClass) matchRaw(r rune) bool {
	for _, rg := range c.ranges {
		if r >= rg.lo && r <= rg.hi {
			return true
		}
	}
	for _, p := range c.preds {
		if p(r) {
			return true
		}
	}
	return false
}

func (c *charClass) match(r rune, fold bool) bool {
	ok := c.matchRaw(r)
	if !ok && fold {
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			if c.matchRaw(f) {
				ok = true
				break
			}
		}
	}
	return ok != c.neg
}

// IsWordChar is .NET's \w: letters, non-spacing marks, decimal digits and
// connector punctuation.
func IsWordChar(r rune) bool {
	return unicode.IsLetter(r) || unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Nd, r) || unicode.Is(unicode.Pc, r)
}

func isDigit(r rune) bool { return unicode.Is(unicode.Nd, r) }
func isSpace(r rune) bool { return unicode.IsSpace(r) }

// Regex is a compiled pattern.
type Regex struct {
	pattern    string
	root       *node
	ignoreCase bool
	numGroups  int            // including group 0
	names      map[string]int // named group -> number
	leadingDot bool           // pattern starts with greedy .* (implicit anchor)
	required   []*node        // single-char nodes every match must consume
	overBudget atomic.Bool    // the step budget was hit once (logged)
}

// MaxSteps bounds the backtracking work of one Match/IsMatch call (all
// start positions together). Past it the call reports no match, like a
// .NET Regex with a match timeout, and the first time per pattern it is
// logged. File names come from media folders, so a pathological name must
// not be able to spend the guest's CPU budget.
var MaxSteps = 1_000_000

// BudgetExceeded is called once per pattern when MaxSteps is hit.
var BudgetExceeded = func(pattern string, inputLen int) {
	fmt.Fprintf(os.Stderr, "netregex: step budget exceeded for pattern %q on a %d-character input; treated as no match\n", pattern, inputLen)
}

// Options mirror RegexOptions.
type Options int

const (
	None       Options = 0
	IgnoreCase Options = 1
)

// MustCompile compiles or panics.
func MustCompile(pattern string, opts Options) *Regex {
	re, err := Compile(pattern, opts)
	if err != nil {
		panic(err)
	}
	return re
}

// Compile parses a .NET pattern.
func Compile(pattern string, opts Options) (*Regex, error) {
	p := &parser{src: []rune(pattern), names: map[string]int{}, nextCap: 1}
	root, err := p.parseAlt()
	if err != nil {
		return nil, err
	}
	if p.pos < len(p.src) {
		return nil, fmt.Errorf("netregex: unexpected ')' at %d in %q", p.pos, pattern)
	}
	unnamed := p.nextCap - 1
	names := map[string]int{}
	for i, n := range p.nameOrder {
		names[n] = unnamed + 1 + i
	}
	fixNames(root, names)
	re := &Regex{pattern: pattern, root: root, ignoreCase: opts&IgnoreCase != 0, numGroups: unnamed + 1 + len(p.nameOrder), names: names}
	re.leadingDot = startsWithDotStar(root)
	re.required = requiredSingles(root, nil)
	return re, nil
}

func startsWithDotStar(n *node) bool {
	for n.op == opConcat && len(n.subs) > 0 {
		n = n.subs[0]
	}
	return n.op == opRepeat && !n.lazy && n.min == 0 && n.max == -1 && n.subs[0].op == opAny
}

// requiredSingles collects single-character nodes that any match must
// consume (a cheap prefilter: if the input has no such character, no match).
func requiredSingles(n *node, acc []*node) []*node {
	switch n.op {
	case opLit, opClass:
		return append(acc, n)
	case opConcat:
		for _, s := range n.subs {
			acc = requiredSingles(s, acc)
		}
	case opCap, opAtomic:
		return requiredSingles(n.subs[0], acc)
	case opRepeat:
		if n.min >= 1 {
			return requiredSingles(n.subs[0], acc)
		}
	}
	return acc
}

func fixNames(n *node, names map[string]int) {
	if n.op == opCap && n.name != "" {
		n.cap = names[n.name]
	}
	if n.op == opBackref && n.name != "" {
		n.cap = names[n.name]
	}
	for _, s := range n.subs {
		fixNames(s, names)
	}
}

// String returns the source pattern.
func (re *Regex) String() string { return re.pattern }

// GroupCount is Match.Groups.Count (group 0 included).
func (re *Regex) GroupCount() int { return re.numGroups }

type parser struct {
	src       []rune
	pos       int
	nextCap   int
	nameOrder []string
	names     map[string]int
}

func (p *parser) more() bool { return p.pos < len(p.src) }
func (p *parser) peek() rune { return p.src[p.pos] }

func (p *parser) parseAlt() (*node, error) {
	var alts []*node
	for {
		seq, err := p.parseConcat()
		if err != nil {
			return nil, err
		}
		alts = append(alts, seq)
		if p.more() && p.peek() == '|' {
			p.pos++
			continue
		}
		break
	}
	if len(alts) == 1 {
		return alts[0], nil
	}
	return &node{op: opAlt, subs: alts}, nil
}

func (p *parser) parseConcat() (*node, error) {
	var items []*node
	for p.more() {
		c := p.peek()
		if c == '|' || c == ')' {
			break
		}
		atom, err := p.parseAtom()
		if err != nil {
			return nil, err
		}
		if atom == nil {
			continue
		}
		atom, err = p.parseQuant(atom)
		if err != nil {
			return nil, err
		}
		items = append(items, atom)
	}
	if len(items) == 1 {
		return items[0], nil
	}
	if len(items) == 0 {
		return &node{op: opEmpty}, nil
	}
	return &node{op: opConcat, subs: items}, nil
}

func (p *parser) parseQuant(atom *node) (*node, error) {
	for p.more() {
		c := p.peek()
		min, max := -1, -1
		switch c {
		case '*':
			min, max = 0, -1
			p.pos++
		case '+':
			min, max = 1, -1
			p.pos++
		case '?':
			min, max = 0, 1
			p.pos++
		case '{':
			mn, mx, n, ok := parseBraces(p.src[p.pos:])
			if !ok {
				return atom, nil
			}
			min, max = mn, mx
			p.pos += n
		default:
			return atom, nil
		}
		lazy := false
		if p.more() && p.peek() == '?' {
			lazy = true
			p.pos++
		}
		atom = &node{op: opRepeat, subs: []*node{atom}, min: min, max: max, lazy: lazy}
	}
	return atom, nil
}

// parseBraces parses {n}, {n,}, {n,m}; returns consumed rune count.
func parseBraces(s []rune) (int, int, int, bool) {
	i := 1
	readNum := func() (int, bool) {
		start := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if start == i {
			return 0, false
		}
		v, _ := strconv.Atoi(string(s[start:i]))
		return v, true
	}
	mn, ok := readNum()
	if !ok {
		return 0, 0, 0, false
	}
	mx := mn
	if i < len(s) && s[i] == ',' {
		i++
		if v, ok := readNum(); ok {
			mx = v
		} else {
			mx = -1
		}
	}
	if i >= len(s) || s[i] != '}' {
		return 0, 0, 0, false
	}
	return mn, mx, i + 1, true
}

func (p *parser) parseAtom() (*node, error) {
	c := p.peek()
	switch c {
	case '(':
		return p.parseGroup()
	case '[':
		cls, err := p.parseClass()
		if err != nil {
			return nil, err
		}
		return &node{op: opClass, cls: cls}, nil
	case '.':
		p.pos++
		return &node{op: opAny}, nil
	case '^':
		p.pos++
		return &node{op: opBegin}, nil
	case '$':
		p.pos++
		return &node{op: opEnd}, nil
	case '\\':
		return p.parseEscape()
	default:
		p.pos++
		return &node{op: opLit, r: c}, nil
	}
}

func (p *parser) parseGroup() (*node, error) {
	p.pos++ // (
	n := &node{}
	if p.more() && p.peek() == '?' {
		p.pos++
		if !p.more() {
			return nil, fmt.Errorf("netregex: bad group")
		}
		switch p.peek() {
		case ':':
			p.pos++
			n = nil
		case '=', '!':
			n.op = opLook
			n.neg = p.peek() == '!'
			p.pos++
		case '>':
			n.op = opAtomic
			p.pos++
		case '<', '\'':
			open := p.peek()
			p.pos++
			if open == '<' && p.more() && (p.peek() == '=' || p.peek() == '!') {
				n.op = opLook
				n.behind = true
				n.neg = p.peek() == '!'
				p.pos++
				break
			}
			end := '>'
			if open == '\'' {
				end = '\''
			}
			start := p.pos
			for p.more() && p.peek() != end {
				p.pos++
			}
			if !p.more() {
				return nil, fmt.Errorf("netregex: unterminated group name")
			}
			name := string(p.src[start:p.pos])
			p.pos++
			n.op = opCap
			if num, err := strconv.Atoi(name); err == nil {
				n.cap = num
				if num >= p.nextCap {
					p.nextCap = num + 1
				}
			} else {
				n.name = name
				if _, ok := p.names[name]; !ok {
					p.names[name] = len(p.nameOrder)
					p.nameOrder = append(p.nameOrder, name)
				}
			}
		default:
			return nil, fmt.Errorf("netregex: unsupported group construct (?%c", p.peek())
		}
	} else {
		if p.nextCap == 0 {
			p.nextCap = 1
		}
		n.op = opCap
		n.cap = p.nextCap
		p.nextCap++
	}
	if p.nextCap == 0 {
		p.nextCap = 1
	}
	inner, err := p.parseAlt()
	if err != nil {
		return nil, err
	}
	if !p.more() || p.peek() != ')' {
		return nil, fmt.Errorf("netregex: missing ')'")
	}
	p.pos++
	if n == nil {
		return inner, nil
	}
	n.subs = []*node{inner}
	return n, nil
}

func classEscape(r rune) (func(rune) bool, bool) {
	switch r {
	case 'd':
		return isDigit, true
	case 'D':
		return func(c rune) bool { return !isDigit(c) }, true
	case 'w':
		return IsWordChar, true
	case 'W':
		return func(c rune) bool { return !IsWordChar(c) }, true
	case 's':
		return isSpace, true
	case 'S':
		return func(c rune) bool { return !isSpace(c) }, true
	}
	return nil, false
}

func literalEscape(r rune) rune {
	switch r {
	case 'n':
		return '\n'
	case 't':
		return '\t'
	case 'r':
		return '\r'
	case 'f':
		return '\f'
	case 'v':
		return '\v'
	case 'e':
		return 0x1b
	case 'a':
		return 0x07
	}
	return r
}

func (p *parser) parseEscape() (*node, error) {
	p.pos++
	if !p.more() {
		return nil, fmt.Errorf("netregex: trailing backslash")
	}
	c := p.peek()
	p.pos++
	if pred, ok := classEscape(c); ok {
		return &node{op: opClass, cls: &charClass{preds: []func(rune) bool{pred}}}, nil
	}
	switch c {
	case 'b':
		return &node{op: opWordB}, nil
	case 'B':
		return &node{op: opNotWordB}, nil
	case 'A':
		return &node{op: opBegin}, nil
	case 'z', 'Z':
		return &node{op: opEnd}, nil
	case 'k':
		if p.more() && p.peek() == '<' {
			p.pos++
			start := p.pos
			for p.more() && p.peek() != '>' {
				p.pos++
			}
			name := string(p.src[start:p.pos])
			p.pos++
			if num, err := strconv.Atoi(name); err == nil {
				return &node{op: opBackref, cap: num}, nil
			}
			return &node{op: opBackref, name: name}, nil
		}
	case 'u':
		if p.pos+4 <= len(p.src) {
			v, err := strconv.ParseUint(string(p.src[p.pos:p.pos+4]), 16, 32)
			if err == nil {
				p.pos += 4
				return &node{op: opLit, r: rune(v)}, nil
			}
		}
	}
	if c >= '1' && c <= '9' {
		start := p.pos - 1
		for p.more() && p.peek() >= '0' && p.peek() <= '9' {
			p.pos++
		}
		num, _ := strconv.Atoi(string(p.src[start:p.pos]))
		return &node{op: opBackref, cap: num}, nil
	}
	return &node{op: opLit, r: literalEscape(c)}, nil
}

func (p *parser) parseClass() (*charClass, error) {
	p.pos++ // [
	cls := &charClass{}
	if p.more() && p.peek() == '^' {
		cls.neg = true
		p.pos++
	}
	first := true
	for {
		if !p.more() {
			return nil, fmt.Errorf("netregex: unterminated class")
		}
		c := p.peek()
		if c == ']' && !first {
			p.pos++
			break
		}
		first = false
		p.pos++
		var lo rune
		if c == '\\' {
			if !p.more() {
				return nil, fmt.Errorf("netregex: bad class escape")
			}
			e := p.peek()
			p.pos++
			if pred, ok := classEscape(e); ok {
				cls.preds = append(cls.preds, pred)
				continue
			}
			lo = literalEscape(e)
		} else {
			lo = c
		}
		// range?
		if p.pos+1 < len(p.src) && p.peek() == '-' && p.src[p.pos+1] != ']' {
			p.pos++
			hc := p.peek()
			p.pos++
			hi := hc
			if hc == '\\' {
				hi = literalEscape(p.peek())
				p.pos++
			}
			cls.ranges = append(cls.ranges, classRange{lo, hi})
			continue
		}
		cls.ranges = append(cls.ranges, classRange{lo, lo})
	}
	return cls, nil
}

// ---- matching ----

type machine struct {
	re    *Regex
	in    []rune
	caps  []int
	fold  bool
	steps int
	// stop is set once steps passes MaxSteps; every pending branch then
	// fails.
	stop bool
}

func (m *machine) eq(a, b rune) bool {
	if a == b {
		return true
	}
	if !m.fold {
		return false
	}
	for f := unicode.SimpleFold(a); f != a; f = unicode.SimpleFold(f) {
		if f == b {
			return true
		}
	}
	return false
}

func (m *machine) single(n *node, r rune) bool {
	switch n.op {
	case opLit:
		return m.eq(n.r, r)
	case opAny:
		return r != '\n'
	case opClass:
		return n.cls.match(r, m.fold)
	}
	return false
}

func isSingle(n *node) bool { return n.op == opLit || n.op == opAny || n.op == opClass }

func (m *machine) isWordAt(i int) bool { return i >= 0 && i < len(m.in) && IsWordChar(m.in[i]) }

func (m *machine) match(n *node, i int, k func(int) bool) bool {
	if m.stop {
		return false
	}
	m.steps++
	if m.steps > MaxSteps {
		m.stop = true
		return false
	}
	switch n.op {
	case opEmpty:
		return k(i)
	case opLit, opAny, opClass:
		if i < len(m.in) && m.single(n, m.in[i]) {
			return k(i + 1)
		}
		return false
	case opBegin:
		if i == 0 {
			return k(i)
		}
		return false
	case opEnd:
		if i == len(m.in) || (i == len(m.in)-1 && m.in[i] == '\n') {
			return k(i)
		}
		return false
	case opWordB, opNotWordB:
		b := m.isWordAt(i-1) != m.isWordAt(i)
		if b == (n.op == opWordB) {
			return k(i)
		}
		return false
	case opConcat:
		return m.seq(n.subs, 0, i, k)
	case opAlt:
		for _, s := range n.subs {
			if m.match(s, i, k) {
				return true
			}
		}
		return false
	case opCap:
		c := n.cap
		return m.match(n.subs[0], i, func(j int) bool {
			os, oe := m.caps[2*c], m.caps[2*c+1]
			m.caps[2*c], m.caps[2*c+1] = i, j
			if k(j) {
				return true
			}
			m.caps[2*c], m.caps[2*c+1] = os, oe
			return false
		})
	case opBackref:
		c := n.cap
		if 2*c+1 >= len(m.caps) || m.caps[2*c] < 0 {
			return false
		}
		s, e := m.caps[2*c], m.caps[2*c+1]
		j := i
		for x := s; x < e; x++ {
			if j >= len(m.in) || !m.eq(m.in[x], m.in[j]) {
				return false
			}
			j++
		}
		return k(j)
	case opRepeat:
		if isSingle(n.subs[0]) {
			return m.repeatSingle(n, i, k)
		}
		return m.repeat(n, 0, i, k)
	case opAtomic:
		saved := append([]int(nil), m.caps...)
		end := -1
		if !m.match(n.subs[0], i, func(j int) bool { end = j; return true }) {
			copy(m.caps, saved)
			return false
		}
		if k(end) {
			return true
		}
		copy(m.caps, saved)
		return false
	case opLook:
		saved := append([]int(nil), m.caps...)
		found := false
		if n.behind {
			for s := i; s >= 0 && !found; s-- {
				found = m.match(n.subs[0], s, func(j int) bool { return j == i })
			}
		} else {
			found = m.match(n.subs[0], i, func(int) bool { return true })
		}
		if n.neg {
			copy(m.caps, saved)
			if found {
				return false
			}
			return k(i)
		}
		if !found {
			copy(m.caps, saved)
			return false
		}
		if k(i) {
			return true
		}
		copy(m.caps, saved)
		return false
	}
	return false
}

func (m *machine) seq(items []*node, idx, i int, k func(int) bool) bool {
	if idx == len(items) {
		return k(i)
	}
	return m.match(items[idx], i, func(j int) bool { return m.seq(items, idx+1, j, k) })
}

func (m *machine) repeatSingle(n *node, i int, k func(int) bool) bool {
	sub := n.subs[0]
	limit := len(m.in) - i
	if n.max >= 0 && n.max < limit {
		limit = n.max
	}
	count := 0
	for count < limit && m.single(sub, m.in[i+count]) {
		count++
	}
	if count < n.min {
		return false
	}
	if n.lazy {
		for c := n.min; c <= count; c++ {
			if k(i + c) {
				return true
			}
		}
		return false
	}
	for c := count; c >= n.min; c-- {
		if k(i + c) {
			return true
		}
	}
	return false
}

func (m *machine) repeat(n *node, count, i int, k func(int) bool) bool {
	sub := n.subs[0]
	if count < n.min {
		return m.match(sub, i, func(j int) bool { return m.repeat(n, count+1, j, k) })
	}
	canMore := n.max < 0 || count < n.max
	iter := func() bool {
		if !canMore {
			return false
		}
		return m.match(sub, i, func(j int) bool {
			if j == i {
				return false
			}
			return m.repeat(n, count+1, j, k)
		})
	}
	if n.lazy {
		if k(i) {
			return true
		}
		return iter()
	}
	if iter() {
		return true
	}
	return k(i)
}

// ---- results ----

// Group is one capture group of a match. Index and Length are in runes.
type Group struct {
	Success bool
	Value   string
	Index   int
	Length  int
}

// Match is a successful or failed match.
type Match struct {
	Success bool
	re      *Regex
	in      []rune
	caps    []int
}

func (re *Regex) newMachine(in []rune) *machine {
	return &machine{re: re, in: in, caps: make([]int, 2*re.numGroups), fold: re.ignoreCase}
}

func (re *Regex) matchAt(m *machine, start int) bool {
	for i := range m.caps {
		m.caps[i] = -1
	}
	end := -1
	if m.match(re.root, start, func(j int) bool { end = j; return true }) {
		m.caps[0], m.caps[1] = start, end
		return true
	}
	return false
}

func (re *Regex) runFrom(in []rune, from int) *Match {
	m := re.newMachine(in)
	for _, req := range re.required {
		found := false
		for _, c := range in[from:] {
			if m.single(req, c) {
				found = true
				break
			}
		}
		if !found {
			return &Match{re: re, in: in}
		}
	}
	last := len(in)
	if re.leadingDot && !containsNewline(in[from:]) {
		last = from
	}
	for s := from; s <= last; s++ {
		if re.matchAt(m, s) && !m.stop {
			return &Match{Success: true, re: re, in: in, caps: m.caps}
		}
		if m.stop {
			if re.overBudget.CompareAndSwap(false, true) {
				BudgetExceeded(re.pattern, len(in))
			}
			break
		}
	}
	return &Match{re: re, in: in}
}

func containsNewline(r []rune) bool {
	for _, c := range r {
		if c == '\n' {
			return true
		}
	}
	return false
}

// Match finds the leftmost match.
func (re *Regex) Match(s string) *Match { return re.runFrom([]rune(s), 0) }

// IsMatch reports whether s contains a match.
func (re *Regex) IsMatch(s string) bool { return re.Match(s).Success }

// GroupNumber returns the number of a named group, or -1.
func (re *Regex) GroupNumber(name string) int {
	if n, ok := re.names[name]; ok {
		return n
	}
	if n, err := strconv.Atoi(name); err == nil && n < re.numGroups {
		return n
	}
	return -1
}

// Group returns a numbered group.
func (m *Match) Group(n int) Group {
	if !m.Success || n < 0 || 2*n+1 >= len(m.caps) || m.caps[2*n] < 0 {
		return Group{}
	}
	s, e := m.caps[2*n], m.caps[2*n+1]
	return Group{Success: true, Value: string(m.in[s:e]), Index: s, Length: e - s}
}

// Named returns a named group (an unknown name is an unsuccessful group).
func (m *Match) Named(name string) Group {
	if m.re == nil {
		return Group{}
	}
	n := m.re.GroupNumber(name)
	if n < 0 {
		return Group{}
	}
	return m.Group(n)
}

// HasGroup reports whether the pattern defines the named group
// (Groups.TryGetValue).
func (re *Regex) HasGroup(name string) bool { return re.GroupNumber(name) >= 0 }

// Value is group 0.
func (m *Match) Value() string { return m.Group(0).Value }

// GroupCount is Groups.Count.
func (m *Match) GroupCount() int { return m.re.numGroups }

// Input returns the matched input as runes.
func (m *Match) Input() []rune { return m.in }

// Replace replaces every match with repl, expanding $1, ${name} and $$.
func (re *Regex) Replace(s, repl string) string {
	in := []rune(s)
	var b strings.Builder
	pos := 0
	at := 0
	for at <= len(in) {
		mt := re.runFrom(in, at)
		if !mt.Success {
			break
		}
		g := mt.Group(0)
		b.WriteString(string(in[pos:g.Index]))
		b.WriteString(re.expand(mt, repl))
		pos = g.Index + g.Length
		if g.Length == 0 {
			if g.Index < len(in) {
				b.WriteRune(in[g.Index])
			}
			pos = g.Index + 1
			at = pos
		} else {
			at = pos
		}
	}
	if pos < len(in) {
		b.WriteString(string(in[pos:]))
	}
	return b.String()
}

// ReplaceFunc replaces every match with fn(match).
func (re *Regex) ReplaceFunc(s string, fn func(*Match) string) string {
	in := []rune(s)
	var b strings.Builder
	pos, at := 0, 0
	for at <= len(in) {
		mt := re.runFrom(in, at)
		if !mt.Success {
			break
		}
		g := mt.Group(0)
		b.WriteString(string(in[pos:g.Index]))
		b.WriteString(fn(mt))
		pos = g.Index + g.Length
		if g.Length == 0 {
			if g.Index < len(in) {
				b.WriteRune(in[g.Index])
			}
			pos = g.Index + 1
		}
		at = pos
	}
	if pos < len(in) {
		b.WriteString(string(in[pos:]))
	}
	return b.String()
}

// Matches returns every non-overlapping match.
func (re *Regex) Matches(s string) []*Match {
	in := []rune(s)
	var out []*Match
	at := 0
	for at <= len(in) {
		mt := re.runFrom(in, at)
		if !mt.Success {
			break
		}
		out = append(out, mt)
		g := mt.Group(0)
		at = g.Index + g.Length
		if g.Length == 0 {
			at++
		}
	}
	return out
}

func (re *Regex) expand(mt *Match, repl string) string {
	var b strings.Builder
	r := []rune(repl)
	for i := 0; i < len(r); i++ {
		if r[i] != '$' || i+1 >= len(r) {
			b.WriteRune(r[i])
			continue
		}
		nx := r[i+1]
		switch {
		case nx == '$':
			b.WriteRune('$')
			i++
		case nx == '{':
			end := i + 2
			for end < len(r) && r[end] != '}' {
				end++
			}
			if end >= len(r) {
				b.WriteRune('$')
				continue
			}
			name := string(r[i+2 : end])
			if n := re.GroupNumber(name); n >= 0 {
				b.WriteString(mt.Group(n).Value)
			} else {
				b.WriteString(string(r[i : end+1]))
			}
			i = end
		case nx >= '0' && nx <= '9':
			end := i + 1
			for end < len(r) && r[end] >= '0' && r[end] <= '9' {
				end++
			}
			n, _ := strconv.Atoi(string(r[i+1 : end]))
			if n < re.numGroups {
				b.WriteString(mt.Group(n).Value)
			} else {
				b.WriteString(string(r[i:end]))
			}
			i = end - 1
		default:
			b.WriteRune('$')
		}
	}
	return b.String()
}

// Split splits s around matches (like Regex.Split without captures).
func (re *Regex) Split(s string) []string {
	in := []rune(s)
	var out []string
	pos := 0
	for _, mt := range re.Matches(s) {
		g := mt.Group(0)
		out = append(out, string(in[pos:g.Index]))
		pos = g.Index + g.Length
	}
	return append(out, string(in[pos:]))
}
