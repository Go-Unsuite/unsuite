package stdlib

import (
	"go/ast"
	"go/token"
	"go/types"
	"strconv"
	"strings"
)

// builder assembles one if statement. Operands without side effects are used
// as written; anything else is bound once in the if statement's init.
type builder struct {
	r       *rewriter
	f       *file
	a       *assertion
	lhs     []string
	rhs     []string
	direct  []ast.Expr
	bound   map[string]bool
	imports map[string]string
	reason  string
}

// check is a translated assertion: when cond holds (after init), report runs.
// A check without cond is just its report, such as t.Error(msg) for Fail.
type check struct{ init, cond, report string }

// statement is the check as one statement.
func (c check) statement() string {
	if c.cond == "" {
		return c.report
	}
	header := c.cond
	if c.init != "" {
		header = c.init + "; " + c.cond
	}
	return "if " + header + " {\n" + c.report + "\n}"
}

// translate returns the check replacing a, or the reason there is none.
func (r *rewriter) translate(f *file, a *assertion) (check, string) {
	b := &builder{r: r, f: f, a: a, bound: map[string]bool{}, imports: map[string]string{}}
	fatal := a.require || a.name == "FailNow"
	report := "Errorf"
	if fatal {
		report = "Fatalf"
	}
	req := a.required
	var cond, format string
	var args []string
	switch a.name {
	case "Equal", "NotEqual":
		want, got := req[0], req[1]
		kind := b.equality(want, got)
		g, w := b.val(got, "got"), b.val(want, "want")
		verb, equal, differ := "%+v", "", ""
		switch kind {
		case "==":
			verb, equal, differ = b.verb(got), g+" == "+w, g+" != "+w
		case "bytes":
			equal = b.qual("bytes") + ".Equal(" + g + ", " + w + ")"
		case "deep":
			equal = b.qual("reflect") + ".DeepEqual(" + g + ", " + w + ")"
		}
		if differ == "" {
			differ = "!" + equal
		}
		cond = differ
		gp, ga := b.show(got, g, verb)
		wp, wa := b.show(want, w, verb)
		if a.name == "NotEqual" {
			cond = equal
			format, args = b.label(got, "got")+" = "+gp+", want a different value", ga
		} else {
			format, args = b.label(got, "got")+" = "+gp+", want "+wp, append(ga, wa...)
		}
	case "True", "False":
		cond = b.operand(req[0])
		if a.name == "True" {
			cond = b.negate(req[0])
			format = b.label(req[0], "condition") + " is false"
		} else {
			format = b.label(req[0], "condition") + " is true"
		}
	case "Nil", "NotNil":
		t := r.info.TypeOf(req[0])
		if !nilable(t) {
			b.fail(a.name + " on " + typeName(t) + " also treats a typed nil inside an interface as nil, which == nil does not")
			break
		}
		g := b.val(req[0], "got")
		_, isFunc := under(t).(*types.Signature)
		switch {
		case a.name == "Nil" && isFunc:
			cond, format = g+" != nil", b.label(req[0], "got")+" is not nil"
		case a.name == "Nil":
			cond, format, args = g+" != nil", b.label(req[0], "got")+" = %+v, want nil", []string{g}
		default:
			cond, format = g+" == nil", b.label(req[0], "got")+" = nil, want non-nil"
		}
	case "NoError", "Error":
		if t := r.info.TypeOf(req[0]); t == nil || !types.IsInterface(t) {
			b.fail(a.name + " converts a " + typeName(t) + " to error, so a nil pointer is a non-nil error; err != nil would differ")
			break
		}
		e := b.val(req[0], "err")
		if a.name == "NoError" {
			cond, format, args = e+" != nil", b.label(req[0], "")+": %v", []string{e}
			if strings.HasPrefix(format, ": ") {
				format = "unexpected error: %v"
			}
		} else {
			cond, format = e+" == nil", b.label(req[0], "err")+" = nil, want an error"
		}
	case "ErrorIs", "NotErrorIs", "ErrorAs":
		e, target := b.val(req[0], "err"), b.val(req[1], "target")
		errs := b.qual("errors")
		switch a.name {
		case "ErrorIs":
			cond, format = "!"+errs+".Is("+e+", "+target+")", b.label(req[0], "err")+" = %v, want %v"
		case "NotErrorIs":
			cond, format = errs+".Is("+e+", "+target+")", b.label(req[0], "err")+" = %v, want an error other than %v"
		default:
			cond, format = "!"+errs+".As("+e+", "+target+")", b.label(req[0], "err")+" = %v, want an error assignable to %T"
		}
		args = []string{e, target}
	case "EqualError", "ErrorContains":
		if t := r.info.TypeOf(req[0]); t == nil || !types.IsInterface(t) {
			b.fail(a.name + " converts a " + typeName(t) + " to error, so a nil pointer is a non-nil error; err == nil would differ")
			break
		}
		e, s := b.val(req[0], "err"), b.val(req[1], "want")
		sp, sa := b.show(req[1], s, "%q")
		if a.name == "EqualError" {
			cond, format = e+" == nil || "+e+".Error() != "+s, b.label(req[0], "err")+" = %v, want error "+sp
		} else {
			cond, format = e+" == nil || !"+b.qual("strings")+".Contains("+e+".Error(), "+s+")", b.label(req[0], "err")+" = %v, want an error containing "+sp
		}
		args = append([]string{e}, sa...)
	case "Len":
		switch under(r.info.TypeOf(req[0])).(type) {
		case *types.Slice, *types.Array, *types.Map, *types.Chan:
		default:
			if !isString(r.info.TypeOf(req[0])) {
				b.fail("Len on " + typeName(r.info.TypeOf(req[0])) + " has no len() form")
			}
		}
		g := b.bind("got", "len("+text(f, req[0])+")")
		w := b.val(req[1], "want")
		wp, wa := b.show(req[1], w, "%d")
		cond, format, args = g+" != "+w, "len("+b.label(req[0], "value")+") = %d, want "+wp, append([]string{g}, wa...)
	case "Empty", "NotEmpty", "Zero", "NotZero":
		t := r.info.TypeOf(req[0])
		zero := ""
		switch u := under(t).(type) {
		case *types.Basic:
			switch {
			case u.Info()&types.IsString != 0:
				zero = `""`
			case u.Info()&types.IsBoolean != 0:
				zero = "false"
			case u.Info()&types.IsNumeric != 0:
				zero = "0"
			}
		case *types.Slice, *types.Map, *types.Chan:
			if strings.HasSuffix(a.name, "Empty") {
				zero = "len"
			}
		}
		if zero == "" {
			b.fail(a.name + " on " + typeName(t) + " compares through reflection, with no plain comparison form")
			break
		}
		g := b.val(req[0], "got")
		check := g
		if zero == "len" {
			check, zero = "len("+g+")", "0"
		}
		label := b.label(req[0], "value")
		switch a.name {
		case "Empty":
			cond, format, args = check+" != "+zero, label+" = "+b.verb(req[0])+", want empty", []string{g}
		case "Zero":
			cond, format, args = check+" != "+zero, label+" = "+b.verb(req[0])+", want the zero value", []string{g}
		case "NotEmpty":
			cond, format = check+" == "+zero, label+" is empty"
		default:
			cond, format = check+" == "+zero, label+" is the zero value"
		}
	case "Contains", "NotContains":
		cond, format, args = b.contains(req[0], req[1])
	case "Greater", "GreaterOrEqual", "Less", "LessOrEqual":
		x, y := req[0], req[1]
		if !b.ordered(x, y) {
			b.fail(a.name + " on " + typeName(r.info.TypeOf(x)) + " and " + typeName(r.info.TypeOf(y)) + " has no operator form")
			break
		}
		g, w := b.val(x, "got"), b.val(y, "want")
		op := map[string]string{"Greater": ">", "GreaterOrEqual": ">=", "Less": "<", "LessOrEqual": "<="}[a.name]
		inverse := map[string]string{">": "<=", ">=": "<", "<": ">=", "<=": ">"}[op]
		verb := b.verb(x)
		wp, wa := b.show(y, w, verb)
		cond, format, args = g+" "+inverse+" "+w, b.label(x, "got")+" = "+verb+", want "+op+" "+wp, append([]string{g}, wa...)
	case "Positive", "Negative":
		u, ok := under(r.info.TypeOf(req[0])).(*types.Basic)
		if !ok || u.Info()&types.IsNumeric == 0 || u.Info()&types.IsComplex != 0 {
			b.fail(a.name + " on " + typeName(r.info.TypeOf(req[0])) + " has no operator form")
			break
		}
		g := b.val(req[0], "got")
		op, inverse := "> 0", " <= 0"
		if a.name == "Negative" {
			op, inverse = "< 0", " >= 0"
		}
		cond, format, args = g+inverse, b.label(req[0], "got")+" = "+b.verb(req[0])+", want "+op, []string{g}
	case "Same", "NotSame":
		tw, tg := r.info.TypeOf(req[0]), r.info.TypeOf(req[1])
		if _, ok := under(tg).(*types.Pointer); !ok || !types.Identical(tw, tg) {
			b.fail(a.name + " on " + typeName(tw) + " and " + typeName(tg) + " also checks the dynamic types; == needs two pointers of one type")
			break
		}
		g, w := b.val(req[1], "got"), b.val(req[0], "want")
		if a.name == "Same" {
			cond, format, args = g+" != "+w, b.label(req[1], "got")+" = %p, want %p", []string{g, w}
		} else {
			cond, format, args = g+" == "+w, b.label(req[1], "got")+" = %p, want a different pointer", []string{g}
		}
	case "Regexp", "NotRegexp":
		rx, str := req[0], req[1]
		if !isString(r.info.TypeOf(str)) {
			b.fail(a.name + " formats a " + typeName(r.info.TypeOf(str)) + " with fmt.Sprint before matching; match a string instead")
			break
		}
		g := b.val(str, "got")
		var matcher, shown string
		switch {
		case isNamedPointer(r.info.TypeOf(rx), "regexp", "Regexp"):
			matcher = b.val(rx, "re")
			shown = matcher
		case isString(r.info.TypeOf(rx)):
			shown = b.val(rx, "pattern")
			matcher = b.qual("regexp") + ".MustCompile(" + shown + ")"
		default:
			b.fail(a.name + " formats a " + typeName(r.info.TypeOf(rx)) + " pattern with fmt.Sprint; pass a string or *regexp.Regexp")
		}
		cond = matcher + ".MatchString(" + g + ")"
		if a.name == "Regexp" {
			cond = "!" + cond
			format = b.label(str, "got") + " = %q, want a match for %q"
		} else {
			format = b.label(str, "got") + " = %q, want no match for %q"
		}
		args = []string{g, shown}
	case "Fail", "FailNow":
		if len(a.messages) == 0 {
			method := "Error"
			if fatal {
				method = "Fatal"
			}
			b.direct = append(b.direct, req[0])
			if reason := b.conflicts(); reason != "" {
				return check{}, reason
			}
			return check{report: a.t + "." + method + "(" + text(f, req[0]) + ")"}, ""
		}
		b.direct = append(b.direct, req[0])
		cond, format, args = "", "%s", []string{text(f, req[0])}
	default:
		return check{}, "no standard library form gives the same result; rewrite it by hand or keep testify"
	}
	if b.reason != "" {
		return check{}, b.reason
	}
	suffix, extra := b.message()
	if b.reason != "" {
		return check{}, b.reason
	}
	if reason := b.conflicts(); reason != "" {
		return check{}, reason
	}
	for p, name := range b.imports {
		f.add[p] = name
	}
	all := append([]string{strconv.Quote(format + suffix)}, append(args, extra...)...)
	return check{init: b.init(), cond: cond, report: a.t + "." + report + "(" + strings.Join(all, ", ") + ")"}, ""
}

func (b *builder) fail(reason string) {
	if b.reason == "" {
		b.reason = reason
	}
}

func (b *builder) val(e ast.Expr, name string) string {
	if b.simple(e) {
		b.direct = append(b.direct, e)
		return text(b.f, e)
	}
	return b.bind(name, b.operand(e))
}

// operand is e's source, parenthesized when a composite literal in it would
// read as the if statement's opening brace.
func (b *builder) operand(e ast.Expr) string {
	if headerParens(e) {
		return "(" + text(b.f, e) + ")"
	}
	return text(b.f, e)
}

// headerParens reports a composite literal of a named type outside any
// brackets, which an if header cannot hold unparenthesized.
func headerParens(e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.ParenExpr, *ast.FuncLit:
			return false
		case *ast.CallExpr:
			found = found || headerParens(n.Fun)
			return false
		case *ast.IndexExpr:
			found = found || headerParens(n.X)
			return false
		case *ast.CompositeLit:
			switch n.Type.(type) {
			case *ast.Ident, *ast.SelectorExpr, *ast.IndexExpr, *ast.IndexListExpr:
				found = true
			}
			return false
		}
		return !found
	})
	return found
}

func (b *builder) bind(name, rhs string) string {
	b.lhs, b.rhs = append(b.lhs, name), append(b.rhs, rhs)
	b.bound[name] = true
	return name
}

func (b *builder) init() string {
	if len(b.lhs) == 0 {
		return ""
	}
	return strings.Join(b.lhs, ", ") + " := " + strings.Join(b.rhs, ", ")
}

// conflicts reports a bound name that would hide a variable of the same name
// that an operand used as written, or a message, still refers to.
func (b *builder) conflicts() string {
	reason := ""
	for _, e := range append(append([]ast.Expr{}, b.direct...), b.a.messages...) {
		ast.Inspect(e, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && b.bound[id.Name] && reason == "" {
				reason = "the rewrite binds " + id.Name + ", which would hide the " + id.Name + " the assertion also uses"
			}
			return true
		})
	}
	return reason
}

// simple reports an operand that is cheap and side-effect free to evaluate
// again in the failure message.
func (b *builder) simple(e ast.Expr) bool {
	if tv, ok := b.r.info.Types[e]; ok && tv.Value != nil {
		return true
	}
	switch e := e.(type) {
	case *ast.Ident, *ast.BasicLit:
		return true
	case *ast.SelectorExpr:
		if s := b.r.info.Selections[e]; s != nil && s.Kind() != types.FieldVal {
			return false
		}
		return b.simple(e.X)
	case *ast.ParenExpr:
		return b.simple(e.X)
	case *ast.StarExpr:
		return b.simple(e.X)
	case *ast.IndexExpr:
		return b.simple(e.X) && b.simple(e.Index)
	}
	return false
}

// qual is the name to qualify a standard library package with at the
// assertion, importing it if needed: its own name, or std<name> when the file
// or scope already uses that, as goravel's own errors package does.
func (b *builder) qual(importPath string) string {
	pos := b.a.call.Pos()
	// visible reports that name still means the package at the assertion.
	visible := func(name string) bool {
		_, obj := b.r.p.Types.Scope().Innermost(pos).LookupParent(name, pos)
		if obj == nil {
			return true
		}
		pn, ok := obj.(*types.PkgName)
		return ok && pn.Imported().Path() == importPath
	}
	use := func(name string) string {
		if !visible(name) {
			b.fail(name + " here names something else, so the rewrite cannot use package " + importPath)
		}
		return name
	}
	if name, ok := b.f.add[importPath]; ok {
		return use(name)
	}
	base := importPath[strings.LastIndex(importPath, "/")+1:]
	taken := map[string]bool{}
	for _, im := range b.f.ast.Imports {
		p, _ := strconv.Unquote(im.Path.Value)
		local := p[strings.LastIndex(p, "/")+1:]
		if im.Name != nil {
			local = im.Name.Name
		}
		if p == importPath && local != "_" && local != "." {
			return use(local)
		}
		taken[local] = true
	}
	for p, n := range b.f.add {
		if p != importPath {
			taken[n] = true
		}
	}
	for _, name := range []string{base, "std" + base} {
		if !taken[name] && visible(name) {
			b.imports[importPath] = name
			return name
		}
	}
	b.fail("both " + base + " and std" + base + " name something else here, so the rewrite cannot import " + importPath)
	return base
}

// message renders testify's msgAndArgs as a suffix to the format string.
func (b *builder) message() (string, []string) {
	m := b.a.messages
	if len(m) == 0 {
		return "", nil
	}
	var rest []string
	for _, e := range m[1:] {
		rest = append(rest, text(b.f, e))
	}
	if lit, ok := m[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
		s, err := strconv.Unquote(lit.Value)
		if err == nil {
			if len(m) == 1 && !b.a.formatted {
				return ": " + strings.ReplaceAll(s, "%", "%%"), nil
			}
			return ": " + s, rest
		}
	}
	if len(m) == 1 && !b.a.formatted {
		if isString(b.r.info.TypeOf(m[0])) {
			return ": %s", []string{text(b.f, m[0])}
		}
		return ": %+v", []string{text(b.f, m[0])}
	}
	return ": %s", []string{b.qual("fmt") + ".Sprintf(" + strings.Join(append([]string{text(b.f, m[0])}, rest...), ", ") + ")"}
}

// label is the operand's source for the failure message, or fallback when
// the source is long, spans lines or holds quotes that would need escaping.
func (b *builder) label(e ast.Expr, fallback string) string {
	s := text(b.f, e)
	if call, ok := e.(*ast.CallExpr); ok && (len(s) > 30 || strings.ContainsAny(s, "\"`")) {
		s = text(b.f, call.Fun)
	}
	if strings.ContainsAny(s, "\n\"`") || len(s) > 60 {
		return fallback
	}
	return strings.ReplaceAll(s, "%", "%%")
}

// show returns the format piece and arguments that print an operand: a
// number or character literal prints as written, anything else through verb.
func (b *builder) show(e ast.Expr, value, verb string) (string, []string) {
	// Strings stay arguments: inlined they would need escaped quotes.
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind == token.STRING || value != text(b.f, e) {
		return verb, []string{value}
	}
	return strings.ReplaceAll(lit.Value, "%", "%%"), nil
}

func (b *builder) verb(e ast.Expr) string {
	t := b.r.info.TypeOf(e)
	if t != nil && isString(t) {
		return "%q"
	}
	if _, ok := under(t).(*types.Basic); ok {
		return "%v"
	}
	return "%+v"
}

// negate returns the condition under which e is false.
func (b *builder) negate(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.BinaryExpr:
		x, y := b.operand(e.X), b.operand(e.Y)
		switch e.Op {
		case token.EQL:
			return x + " != " + y
		case token.NEQ:
			return x + " == " + y
		}
		// Without NaN, !(x < y) is x >= y.
		if u, ok := under(b.r.info.TypeOf(e.X)).(*types.Basic); ok && u.Info()&(types.IsInteger|types.IsString) != 0 {
			if op, ok := map[token.Token]string{token.LSS: " >= ", token.GTR: " <= ", token.LEQ: " > ", token.GEQ: " < "}[e.Op]; ok {
				return x + op + y
			}
		}
		return "!(" + text(b.f, e) + ")"
	case *ast.UnaryExpr:
		if e.Op == token.NOT {
			return b.operand(e.X)
		}
	case *ast.Ident, *ast.SelectorExpr, *ast.CallExpr, *ast.ParenExpr, *ast.IndexExpr:
		return "!" + b.operand(e)
	}
	return "!(" + text(b.f, e) + ")"
}

// equality picks the comparison testify's ObjectsAreEqual amounts to:
// == for basic values, bytes.Equal for []byte, reflect.DeepEqual otherwise.
func (b *builder) equality(want, got ast.Expr) string {
	tw, tg := b.r.info.TypeOf(want), b.r.info.TypeOf(got)
	if tw == nil || tg == nil || isUntypedNil(tw) || isUntypedNil(tg) {
		b.fail("comparing with nil; Nil or NotNil has the exact form")
		return ""
	}
	if _, ok := under(tg).(*types.Signature); ok {
		b.fail("it compares func values, which only nil equals")
		return ""
	}
	if basic(tw) && basic(tg) && (types.Identical(tw, tg) || (b.constant(want) && types.AssignableTo(tw, tg)) || (b.constant(got) && types.AssignableTo(tg, tw))) {
		return "=="
	}
	if types.Identical(tw, tg) {
		if s, ok := tw.Underlying().(*types.Slice); ok {
			if e, ok := s.Elem().Underlying().(*types.Basic); ok && e.Kind() == types.Byte {
				return "bytes"
			}
		}
	}
	return "deep"
}

// ordered reports operands testify compares with < and >: the same ordered
// basic type, or one an untyped constant of the other's type.
func (b *builder) ordered(x, y ast.Expr) bool {
	tx, ty := b.r.info.TypeOf(x), b.r.info.TypeOf(y)
	isOrdered := func(t types.Type) bool {
		u, ok := under(t).(*types.Basic)
		return ok && u.Info()&types.IsOrdered != 0
	}
	return isOrdered(tx) && isOrdered(ty) && (types.Identical(tx, ty) || (b.constant(x) && types.AssignableTo(tx, ty)) || (b.constant(y) && types.AssignableTo(ty, tx)))
}

func (b *builder) contains(s, e ast.Expr) (string, string, []string) {
	ts, te := b.r.info.TypeOf(s), b.r.info.TypeOf(e)
	not := b.a.name == "NotContains"
	want := "it to contain"
	if not {
		want = "it not to contain"
	}
	matches := func(elem types.Type) bool {
		return basic(elem) && (types.Identical(elem, te) || (b.constant(e) && types.AssignableTo(te, elem)))
	}
	switch u := under(ts).(type) {
	case *types.Basic:
		if u.Info()&types.IsString != 0 && isString(te) {
			g, w := b.val(s, "got"), b.val(e, "want")
			cond := b.qual("strings") + ".Contains(" + g + ", " + w + ")"
			if !not {
				cond = "!" + cond
			}
			wp, wa := b.show(e, w, "%q")
			return cond, b.label(s, "got") + " = %q, want " + want + " " + wp, append([]string{g}, wa...)
		}
	case *types.Slice:
		if matches(u.Elem()) {
			g, w := b.val(s, "got"), b.val(e, "want")
			cond := b.qual("slices") + ".Contains(" + g + ", " + w + ")"
			if !not {
				cond = "!" + cond
			}
			wp, wa := b.show(e, w, b.verb(e))
			return cond, b.label(s, "got") + " = %v, want " + want + " " + wp, append([]string{g}, wa...)
		}
	case *types.Map:
		if matches(u.Key()) {
			if !b.simple(s) || !b.simple(e) {
				b.fail("Contains on a map needs its operands bound twice; bind them to variables first")
				return "", "", nil
			}
			b.direct = append(b.direct, s, e)
			b.lhs, b.rhs = []string{"_", "ok"}, []string{text(b.f, s) + "[" + text(b.f, e) + "]"}
			b.bound["ok"] = true
			cond := "!ok"
			if not {
				cond = "ok"
			}
			wp, wa := b.show(e, text(b.f, e), b.verb(e))
			return cond, b.label(s, "got") + " = %v, want " + want + " key " + wp, append([]string{text(b.f, s)}, wa...)
		}
	}
	b.fail(b.a.name + " on " + typeName(ts) + " and " + typeName(te) + " compares through reflection, with no plain form")
	return "", "", nil
}

func (b *builder) constant(e ast.Expr) bool {
	tv, ok := b.r.info.Types[e]
	return ok && tv.Value != nil
}

func under(t types.Type) types.Type {
	if t == nil {
		return nil
	}
	return t.Underlying()
}

func basic(t types.Type) bool {
	u, ok := under(t).(*types.Basic)
	return ok && u.Kind() != types.UntypedNil && u.Kind() != types.UnsafePointer
}

func isUntypedNil(t types.Type) bool {
	u, ok := t.(*types.Basic)
	return ok && u.Kind() == types.UntypedNil
}

// nilable reports types whose == nil matches testify's reflection-based nil
// check. error is included: only a typed nil pointer stored in an error
// differs, which is itself a bug the stricter check reports.
func nilable(t types.Type) bool {
	if t == nil {
		return false
	}
	if types.Identical(t, types.Universe.Lookup("error").Type()) {
		return true
	}
	switch u := t.Underlying().(type) {
	case *types.Pointer, *types.Map, *types.Slice, *types.Chan, *types.Signature:
		return true
	case *types.Basic:
		return u.Kind() == types.UnsafePointer
	}
	return false
}

func typeName(t types.Type) string {
	if t == nil {
		return "an unknown type"
	}
	return types.TypeString(t, func(p *types.Package) string { return p.Name() })
}
