package find

import (
	"fmt"
	"math"

	"github.com/routis819/z9/internal/datum"
	"github.com/routis819/z9/internal/z9err"
	"github.com/routis819/z9/internal/z9uri"
	"github.com/routis819/z9/internal/z9wire"
)

// CompilePred parses and type-checks a pure S-expression predicate string.
func CompilePred(src string) (*Pred, error) {
	v, err := datum.ParseSingle(src)
	if err != nil {
		return nil, z9err.New(z9err.CodeInvalidArg, fmt.Sprintf("invalid predicate syntax: %v", err))
	}
	return compilePredValue(v)
}

func compilePredValue(v datum.Value) (*Pred, error) {
	switch v.Kind {
	case datum.KindBool:
		return &Pred{op: predBool, boolVal: v.Bool}, nil
	case datum.KindPair:
		elems, ok := v.ToSlice()
		if !ok || len(elems) == 0 {
			return nil, z9err.New(z9err.CodeInvalidArg, "predicate expression must be a proper non-empty list")
		}
		if elems[0].Kind != datum.KindSymbol {
			return nil, z9err.New(z9err.CodeInvalidArg, "predicate operator must be a symbol")
		}
		return compilePredForm(elems[0].Str, elems[1:])
	default:
		return nil, z9err.New(z9err.CodeInvalidArg, "predicate must be a boolean or operator list")
	}
}

func compilePredForm(head string, args []datum.Value) (*Pred, error) {
	switch head {
	case "and", "or":
		children := make([]*Pred, 0, len(args))
		needs := false
		for _, a := range args {
			ch, err := compilePredValue(a)
			if err != nil {
				return nil, err
			}
			needs = needs || ch.needsStat
			children = append(children, ch)
		}
		op := predAnd
		if head == "or" {
			op = predOr
		}
		return &Pred{op: op, needsStat: needs, children: children}, nil

	case "not":
		if len(args) != 1 {
			return nil, z9err.New(z9err.CodeInvalidArg, "'not' requires exactly 1 argument")
		}
		ch, err := compilePredValue(args[0])
		if err != nil {
			return nil, err
		}
		return &Pred{op: predNot, needsStat: ch.needsStat, children: []*Pred{ch}}, nil

	case "kind":
		if len(args) == 0 {
			return nil, z9err.New(z9err.CodeInvalidArg, "'kind' requires at least 1 kind symbol")
		}
		var mask uint16
		for _, a := range args {
			if a.Kind != datum.KindSymbol {
				return nil, z9err.New(z9err.CodeInvalidArg, "'kind' arguments must be symbols")
			}
			rk, ok := z9wire.ParseResKind(a.Str)
			if !ok {
				return nil, z9err.New(z9err.CodeInvalidArg, fmt.Sprintf("unknown resource kind %q", a.Str))
			}
			mask |= kindBit(rk)
		}
		return &Pred{op: predKind, kindsMask: mask}, nil

	case "glob":
		if len(args) != 2 || args[0].Kind != datum.KindSymbol || args[0].Str != "name" || args[1].Kind != datum.KindString {
			return nil, z9err.New(z9err.CodeInvalidArg, "expected (glob name \"<pattern>\")")
		}
		if err := z9uri.ValidateGlob(args[1].Str); err != nil {
			return nil, err
		}
		return &Pred{op: predNameGlob, strVal: args[1].Str}, nil

	case "mtime-within", "mtime-older":
		if len(args) != 1 {
			return nil, z9err.New(z9err.CodeInvalidArg, fmt.Sprintf("%q requires 1 duration argument", head))
		}
		dur, err := compileDurationNS(args[0])
		if err != nil {
			return nil, err
		}
		op := predMtimeWithin
		if head == "mtime-older" {
			op = predMtimeOlder
		}
		return &Pred{op: op, needsStat: true, intVal: dur}, nil

	case "=", "<", "<=", ">", ">=":
		return compileComparison(head, args)

	default:
		return nil, z9err.New(z9err.CodeInvalidArg, fmt.Sprintf("unknown predicate operator %q", head))
	}
}

func compileComparison(opStr string, args []datum.Value) (*Pred, error) {
	if len(args) != 2 || args[0].Kind != datum.KindSymbol {
		return nil, z9err.New(z9err.CodeInvalidArg, fmt.Sprintf("expected (%s <field> <value>)", opStr))
	}
	cmp := parseCmpOp(opStr)
	field := args[0].Str
	rhs := args[1]

	switch field {
	case "name", "uri":
		if cmp != cmpEq {
			return nil, z9err.New(z9err.CodeInvalidArg, fmt.Sprintf("field %q only supports '=' comparison", field))
		}
		if rhs.Kind != datum.KindString {
			return nil, z9err.New(z9err.CodeInvalidArg, fmt.Sprintf("field %q requires a string literal", field))
		}
		pOp := predNameEq
		if field == "uri" {
			pOp = predURIEq
		}
		return &Pred{op: pOp, strVal: rhs.Str}, nil

	case "depth":
		if rhs.Kind != datum.KindInt {
			return nil, z9err.New(z9err.CodeInvalidArg, "'depth' comparison requires an int64 literal")
		}
		return &Pred{op: predDepthCmp, cmp: cmp, intVal: rhs.Int}, nil

	case "size":
		if rhs.Kind != datum.KindInt {
			return nil, z9err.New(z9err.CodeInvalidArg, "'size' comparison requires an int64 literal")
		}
		return &Pred{op: predSizeCmp, needsStat: true, cmp: cmp, intVal: rhs.Int}, nil

	case "mtime":
		if rhs.Kind != datum.KindInt {
			return nil, z9err.New(z9err.CodeInvalidArg, "'mtime' comparison requires an int64 UTC nanosecond timestamp")
		}
		return &Pred{op: predMtimeCmp, needsStat: true, cmp: cmp, intVal: rhs.Int}, nil

	default:
		return nil, z9err.New(z9err.CodeInvalidArg, fmt.Sprintf("unknown comparison field %q", field))
	}
}

func parseCmpOp(s string) cmpOp {
	switch s {
	case "=":
		return cmpEq
	case "<":
		return cmpLt
	case "<=":
		return cmpLe
	case ">":
		return cmpGt
	case ">=":
		return cmpGe
	default:
		return 0
	}
}

func compileDurationNS(v datum.Value) (int64, error) {
	if v.Kind == datum.KindInt {
		if v.Int < 0 {
			return 0, z9err.New(z9err.CodeInvalidArg, "duration must be non-negative")
		}
		return v.Int, nil
	}
	if v.Kind == datum.KindPair {
		elems, ok := v.ToSlice()
		if !ok || len(elems) != 2 || elems[0].Kind != datum.KindSymbol || elems[1].Kind != datum.KindInt {
			return 0, z9err.New(z9err.CodeInvalidArg, "duration form must be (<unit> <non-negative-int64>)")
		}
		n := elems[1].Int
		if n < 0 {
			return 0, z9err.New(z9err.CodeInvalidArg, "duration must be non-negative")
		}
		var mult int64
		switch elems[0].Str {
		case "ns":
			mult = 1
		case "ms":
			mult = 1_000_000
		case "sec":
			mult = 1_000_000_000
		case "min":
			mult = 60 * 1_000_000_000
		case "hour":
			mult = 3600 * 1_000_000_000
		case "day":
			mult = 86400 * 1_000_000_000
		default:
			return 0, z9err.New(z9err.CodeInvalidArg, fmt.Sprintf("unknown duration unit %q", elems[0].Str))
		}
		if n > math.MaxInt64/mult {
			return 0, z9err.New(z9err.CodeInvalidArg, "duration overflows int64 nanoseconds")
		}
		return n * mult, nil
	}
	return 0, z9err.New(z9err.CodeInvalidArg, "duration must be int64 nanoseconds or (<unit> <int64>)")
}
