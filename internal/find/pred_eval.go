// Package find implements z9's pure read-only namespace tree discovery utility
// over the abstract z9ro.Session asynchronous batch interface.
package find

import (
	"math"

	"github.com/routis819/z9/internal/z9uri"
	"github.com/routis819/z9/internal/z9wire"
)

// Candidate holds entry attributes available during predicate evaluation.
type Candidate struct {
	URI   string
	Name  string
	Kind  z9wire.ResKind
	Depth int64
	Meta  z9wire.Meta
}

type predOp uint8

const (
	predBool predOp = iota + 1
	predAnd
	predOr
	predNot
	predKind
	predNameEq
	predNameGlob
	predURIEq
	predDepthCmp
	predSizeCmp
	predMtimeCmp
	predMtimeWithin
	predMtimeOlder
)

type cmpOp uint8

const (
	cmpEq cmpOp = iota + 1
	cmpLt
	cmpLe
	cmpGt
	cmpGe
)

// Pred is a compiled, guaranteed-terminating pure predicate AST node.
type Pred struct {
	op        predOp
	needsStat bool
	boolVal   bool
	cmp       cmpOp
	strVal    string
	intVal    int64
	kindsMask uint16
	children  []*Pred
}

// TruePred returns a constant #t predicate requiring no metadata.
func TruePred() *Pred {
	return &Pred{op: predBool, boolVal: true}
}

// NeedsStat reports whether evaluating p can ever access size or mtime metadata.
func (p *Pred) NeedsStat() bool {
	return p != nil && p.needsStat
}

// Eval evaluates p purely against c and anchorTimeNS without side effects.
func (p *Pred) Eval(c Candidate, anchorTimeNS int64) bool {
	if p == nil {
		return false
	}
	switch p.op {
	case predBool:
		return p.boolVal
	case predAnd:
		for _, ch := range p.children {
			if !ch.Eval(c, anchorTimeNS) {
				return false
			}
		}
		return true
	case predOr:
		for _, ch := range p.children {
			if ch.Eval(c, anchorTimeNS) {
				return true
			}
		}
		return false
	case predNot:
		return !p.children[0].Eval(c, anchorTimeNS)
	case predKind:
		return (p.kindsMask & kindBit(c.Kind)) != 0
	case predNameEq:
		return c.Name == p.strVal
	case predNameGlob:
		ok, _ := z9uri.MatchGlob(p.strVal, c.Name)
		return ok
	case predURIEq:
		return c.URI == p.strVal
	case predDepthCmp:
		return evalCmp(p.cmp, c.Depth, p.intVal)
	case predSizeCmp:
		if !c.Meta.HasSize {
			return false
		}
		return evalCmp(p.cmp, c.Meta.Size, p.intVal)
	case predMtimeCmp:
		if !c.Meta.HasMtime {
			return false
		}
		return evalCmp(p.cmp, c.Meta.MtimeNS, p.intVal)
	case predMtimeWithin:
		if !c.Meta.HasMtime {
			return false
		}
		return subLessOrEqual(anchorTimeNS, c.Meta.MtimeNS, p.intVal)
	case predMtimeOlder:
		if !c.Meta.HasMtime {
			return false
		}
		return !subLessOrEqual(anchorTimeNS, c.Meta.MtimeNS, p.intVal)
	default:
		return false
	}
}

func evalCmp(op cmpOp, lhs, rhs int64) bool {
	switch op {
	case cmpEq:
		return lhs == rhs
	case cmpLt:
		return lhs < rhs
	case cmpLe:
		return lhs <= rhs
	case cmpGt:
		return lhs > rhs
	case cmpGe:
		return lhs >= rhs
	default:
		return false
	}
}

// subLessOrEqual checks (anchor - mtime <= dur) using overflow-safe comparison:
// anchor - mtime <= dur  <=>  mtime >= anchor - dur.
func subLessOrEqual(anchor, mtime, dur int64) bool {
	var minMtime int64
	if dur > 0 && anchor < math.MinInt64+dur {
		minMtime = math.MinInt64
	} else {
		minMtime = anchor - dur
	}
	return mtime >= minMtime
}

func kindBit(k z9wire.ResKind) uint16 {
	switch k {
	case z9wire.KindFile:
		return 1 << 0
	case z9wire.KindDir:
		return 1 << 1
	case z9wire.KindSymlink:
		return 1 << 2
	case z9wire.KindStream:
		return 1 << 3
	case z9wire.KindProc:
		return 1 << 4
	case z9wire.KindMount:
		return 1 << 5
	default:
		return 1 << 6
	}
}
