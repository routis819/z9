package datum

import (
	"io"
	"strings"

	"github.com/routis819/z9/internal/z9err"
)

// ParseSingle parses exactly one top-level datum from src, rejecting trailing non-comment tokens.
func ParseSingle(src string) (Value, error) {
	r := NewReader(strings.NewReader(src))
	v, err := r.Next()
	if err != nil {
		if err == io.EOF {
			return Value{}, z9err.New(z9err.CodeSyntaxErr, "empty datum expression")
		}
		return Value{}, err
	}
	if _, err := r.Next(); err != io.EOF {
		if err != nil {
			return Value{}, err
		}
		return Value{}, z9err.New(z9err.CodeSyntaxErr, "unexpected trailing datum token")
	}
	return v, nil
}

// Next reads the next top-level datum, returning (Value{}, io.EOF) on clean EOF.
func (d *Reader) Next() (Value, error) {
	for {
		b, err := d.skipAtmosphere()
		if err != nil {
			return Value{}, err
		}
		if b == '#' {
			val, skipped, err := d.readHashOrComment()
			if err != nil {
				return Value{}, err
			}
			if skipped {
				continue
			}
			return val, nil
		}
		return d.readStarted(b)
	}
}

func (d *Reader) readHashOrComment() (Value, bool, error) {
	n, err := d.readByte()
	if err != nil {
		if err == io.EOF {
			return Value{}, false, syntaxErr("unexpected EOF after '#'")
		}
		return Value{}, false, err
	}
	switch n {
	case '|':
		if err := d.skipBlockComment(); err != nil {
			return Value{}, false, err
		}
		return Value{}, true, nil
	case ';':
		if _, err := d.Next(); err != nil {
			if err == io.EOF {
				return Value{}, false, syntaxErr("unexpected EOF in '#;' datum comment")
			}
			return Value{}, false, err
		}
		return Value{}, true, nil
	default:
		v, err := d.readHashToken(n)
		return v, false, err
	}
}

func (d *Reader) readStarted(b byte) (Value, error) {
	switch b {
	case '(':
		return d.readList()
	case ')':
		return Value{}, syntaxErr("unexpected ')'")
	case '"':
		s, err := d.readString()
		if err != nil {
			return Value{}, err
		}
		return String(s), nil
	case '\'', '`', ',':
		return Value{}, syntaxErr("quote shorthands are excluded from z9wire datum subset")
	case '|':
		return Value{}, syntaxErr("vertical-bar escaped symbols are excluded from z9wire datum subset")
	default:
		tok, err := d.readToken(b)
		if err != nil {
			return Value{}, err
		}
		if tok == "." {
			return Value{}, syntaxErr("unexpected '.' outside dotted pair")
		}
		return parseAtom(tok)
	}
}

func (d *Reader) readHashToken(second byte) (Value, error) {
	switch second {
	case '(':
		return Value{}, syntaxErr("vectors '#(...)' are excluded from z9wire datum subset")
	case 't', 'f':
		if nb, err := d.readByte(); err == nil {
			if !isDelimiter(nb) {
				return Value{}, syntaxErr("unsupported '#' literal in z9wire datum subset")
			}
			d.unreadByte(nb)
		} else if err != io.EOF {
			return Value{}, err
		}
		return Bool(second == 't'), nil
	default:
		return Value{}, syntaxErr("datum labels and extended '#' literals are excluded from z9wire subset")
	}
}

func (d *Reader) readList() (Value, error) {
	var items []Value
	for {
		b, err := d.skipAtmosphere()
		if err != nil {
			if err == io.EOF {
				return Value{}, syntaxErr("unterminated list '('")
			}
			return Value{}, err
		}
		if b == ')' {
			return List(items...), nil
		}
		if b == '#' {
			v, skipped, err := d.readHashOrComment()
			if err != nil {
				return Value{}, err
			}
			if !skipped {
				items = append(items, v)
			}
			continue
		}
		if b == '.' {
			nb, err := d.readByte()
			if err != nil {
				if err == io.EOF {
					return Value{}, syntaxErr("unterminated dotted pair")
				}
				return Value{}, err
			}
			if isDelimiter(nb) {
				d.unreadByte(nb)
				if len(items) == 0 {
					return Value{}, syntaxErr("dotted pair missing car element before '.'")
				}
				cdrVal, err := d.readListElementBeforeClose()
				if err != nil {
					return Value{}, err
				}
				cur := cdrVal
				for i := len(items) - 1; i >= 0; i-- {
					cur = Pair(items[i], cur)
				}
				return cur, nil
			}
			d.unreadByte(nb)
		}
		v, err := d.readStarted(b)
		if err != nil {
			return Value{}, err
		}
		items = append(items, v)
	}
}

func (d *Reader) readListElementBeforeClose() (Value, error) {
	val, err := d.Next()
	if err != nil {
		if err == io.EOF {
			return Value{}, syntaxErr("unexpected EOF after '.' in dotted pair")
		}
		return Value{}, err
	}
	for {
		b, err := d.skipAtmosphere()
		if err != nil {
			if err == io.EOF {
				return Value{}, syntaxErr("missing closing ')' after dotted pair cdr")
			}
			return Value{}, err
		}
		if b == ')' {
			return val, nil
		}
		if b == '#' {
			_, skipped, err := d.readHashOrComment()
			if err != nil {
				return Value{}, err
			}
			if skipped {
				continue
			}
		}
		return Value{}, syntaxErr("multiple elements after '.' in dotted pair")
	}
}
