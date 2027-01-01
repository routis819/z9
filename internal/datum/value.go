// Package datum implements a lookahead-free streaming reader and canonical
// R7RS-small write-simple encoder for z9wire passive records and pure predicates.
package datum

import (
	"fmt"
	"unicode/utf8"
)

// Kind identifies an R7RS write-simple subset datum type.
type Kind uint8

const (
	KindNil Kind = iota
	KindBool
	KindInt
	KindSymbol
	KindString
	KindPair
)

// Value represents an immutable acyclic datum value.
type Value struct {
	Kind Kind
	Bool bool
	Int  int64
	Str  string // Populated for KindSymbol and KindString
	Car  *Value
	Cdr  *Value
}

func Nil() Value                { return Value{Kind: KindNil} }
func Bool(b bool) Value         { return Value{Kind: KindBool, Bool: b} }
func Int(n int64) Value         { return Value{Kind: KindInt, Int: n} }
func Symbol(s string) Value     { return Value{Kind: KindSymbol, Str: s} }
func String(s string) Value     { return Value{Kind: KindString, Str: s} }
func Pair(car, cdr Value) Value { return Value{Kind: KindPair, Car: &car, Cdr: &cdr} }

// List builds a proper list (v[0] v[1] ...).
func List(items ...Value) Value {
	cur := Nil()
	for i := len(items) - 1; i >= 0; i-- {
		cur = Pair(items[i], cur)
	}
	return cur
}

// ToSlice converts a proper list into a slice of values; returns (_, false) on dotted lists.
func (v Value) ToSlice() ([]Value, bool) {
	var out []Value
	cur := v
	for cur.Kind == KindPair {
		out = append(out, *cur.Car)
		cur = *cur.Cdr
	}
	if cur.Kind != KindNil {
		return nil, false
	}
	return out, true
}

// LookupAlist looks up key in a proper association list of (key . val) pairs.
func LookupAlist(alist Value, key string) (Value, bool) {
	cur := alist
	for cur.Kind == KindPair {
		entry := *cur.Car
		if entry.Kind == KindPair && entry.Car.Kind == KindSymbol && entry.Car.Str == key {
			return *entry.Cdr, true
		}
		cur = *cur.Cdr
	}
	return Value{}, false
}

// AppendString appends s encoded as an R7RS-small 7.1.1 string literal.
// Valid printable UTF-8 runes are written verbatim; control chars (< 0x20, 0x7f)
// and invalid raw UTF-8 bytes use semicolon-terminated '\x<hex>;' escapes.
func AppendString(dst []byte, s string) []byte {
	dst = append(dst, '"')
	for i := 0; i < len(s); {
		r, w := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == '"' || r == '\\':
			dst = append(dst, '\\', byte(r))
		case r == '\n':
			dst = append(dst, `\n`...)
		case r == '\r':
			dst = append(dst, `\r`...)
		case r == '\t':
			dst = append(dst, `\t`...)
		case r == utf8.RuneError && w == 1:
			dst = fmt.Appendf(dst, `\x%x;`, s[i])
		case r < 0x20 || r == 0x7f:
			dst = fmt.Appendf(dst, `\x%x;`, uint32(r))
		default:
			dst = append(dst, s[i:i+w]...)
		}
		i += w
	}
	return append(dst, '"')
}
