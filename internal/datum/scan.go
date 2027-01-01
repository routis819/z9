package datum

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/routis819/z9/internal/z9err"
)

// Reader streams top-level R7RS write-simple datums without buffering to EOF.
// Self-delimiting compounds (lists and strings) complete immediately upon ')' or '"'.
type Reader struct {
	r       io.Reader
	oneByte [1]byte
	hasPush bool
	pushed  byte
}

func NewReader(r io.Reader) *Reader {
	return &Reader{r: r}
}

func (d *Reader) readByte() (byte, error) {
	if d.hasPush {
		d.hasPush = false
		return d.pushed, nil
	}
	for {
		n, err := d.r.Read(d.oneByte[:])
		if n == 1 {
			return d.oneByte[0], nil
		}
		if err != nil {
			return 0, err
		}
	}
}

func (d *Reader) unreadByte(b byte) {
	d.hasPush = true
	d.pushed = b
}

func (d *Reader) skipAtmosphere() (byte, error) {
	for {
		b, err := d.readByte()
		if err != nil {
			return 0, err
		}
		if isWhitespace(b) {
			continue
		}
		if b == ';' {
			for {
				cb, err := d.readByte()
				if err != nil {
					return 0, err
				}
				if cb == '\n' {
					break
				}
			}
			continue
		}
		return b, nil
	}
}

func (d *Reader) skipBlockComment() error {
	depth := 1
	for depth > 0 {
		b, err := d.readByte()
		if err != nil {
			if err == io.EOF {
				return syntaxErr("unterminated '#| ... |#' block comment")
			}
			return err
		}
		if b == '#' || b == '|' {
			nb, err := d.readByte()
			if err != nil {
				if err == io.EOF {
					return syntaxErr("unterminated '#| ... |#' block comment")
				}
				return err
			}
			if b == '#' && nb == '|' {
				depth++
			} else if b == '|' && nb == '#' {
				depth--
			} else {
				d.unreadByte(nb)
			}
		}
	}
	return nil
}

func (d *Reader) readString() (string, error) {
	var buf []byte
	for {
		b, err := d.readByte()
		if err != nil {
			if err == io.EOF {
				return "", syntaxErr("unterminated string literal")
			}
			return "", err
		}
		if b == '"' {
			return string(buf), nil
		}
		if b != '\\' {
			buf = append(buf, b)
			continue
		}
		esc, err := d.readByte()
		if err != nil {
			if err == io.EOF {
				return "", syntaxErr("unterminated escape sequence in string literal")
			}
			return "", err
		}
		switch esc {
		case '"', '\\', '|':
			buf = append(buf, esc)
		case 'a':
			buf = append(buf, '\a')
		case 'b':
			buf = append(buf, '\b')
		case 't':
			buf = append(buf, '\t')
		case 'n':
			buf = append(buf, '\n')
		case 'r':
			buf = append(buf, '\r')
		case 'x':
			val, digits, err := d.readHexEscape()
			if err != nil {
				return "", err
			}
			// Preserve raw non-UTF-8 byte fallback (\x80;..\xff;) round-trip fidelity.
			if digits <= 2 && val >= 0x80 && val <= 0xFF {
				buf = append(buf, byte(val))
			} else {
				buf = utf8.AppendRune(buf, rune(val))
			}
		default:
			return "", syntaxErr(fmt.Sprintf("unsupported string escape '\\%c'", esc))
		}
	}
}

func (d *Reader) readHexEscape() (uint32, int, error) {
	var val uint64
	digits := 0
	for {
		b, err := d.readByte()
		if err != nil {
			if err == io.EOF {
				return 0, 0, syntaxErr("unterminated '\\x...;' hex escape")
			}
			return 0, 0, err
		}
		if b == ';' {
			if digits == 0 {
				return 0, 0, syntaxErr("empty '\\x;' hex escape")
			}
			if val > utf8.MaxRune || (val >= 0xD800 && val <= 0xDFFF) {
				return 0, 0, syntaxErr("out-of-range scalar in '\\x...;' hex escape")
			}
			return uint32(val), digits, nil
		}
		var nib uint64
		switch {
		case b >= '0' && b <= '9':
			nib = uint64(b - '0')
		case b >= 'a' && b <= 'f':
			nib = uint64(b - 'a' + 10)
		case b >= 'A' && b <= 'F':
			nib = uint64(b - 'A' + 10)
		default:
			return 0, 0, syntaxErr("invalid hex digit or missing ';' in '\\x...;' escape")
		}
		digits++
		if digits > 6 {
			return 0, 0, syntaxErr("hex escape too long")
		}
		val = (val << 4) | nib
	}
}

func (d *Reader) readToken(first byte) (string, error) {
	buf := []byte{first}
	for {
		b, err := d.readByte()
		if err != nil {
			if err == io.EOF {
				break
			}
			return "", err
		}
		if isDelimiter(b) {
			d.unreadByte(b)
			break
		}
		if b == '\'' || b == '`' || b == ',' || b == '#' {
			return "", syntaxErr("invalid character inside identifier/number token")
		}
		buf = append(buf, b)
	}
	return string(buf), nil
}

func parseAtom(tok string) (Value, error) {
	if looksNumeric(tok) {
		if strings.ContainsAny(tok, ".eEiI/") {
			return Value{}, syntaxErr("inexact or rational numbers are excluded from z9wire subset")
		}
		n, err := strconv.ParseInt(tok, 10, 64)
		if err != nil {
			return Value{}, syntaxErr(fmt.Sprintf("invalid int64 literal %q", tok))
		}
		return Int(n), nil
	}
	if !isValidSymbol(tok) {
		return Value{}, syntaxErr(fmt.Sprintf("invalid symbol %q", tok))
	}
	return Symbol(tok), nil
}

func looksNumeric(tok string) bool {
	if len(tok) == 0 {
		return false
	}
	if tok[0] >= '0' && tok[0] <= '9' {
		return true
	}
	if (tok[0] == '+' || tok[0] == '-') && len(tok) > 1 {
		return (tok[1] >= '0' && tok[1] <= '9') || tok[1] == '.'
	}
	return tok[0] == '.' && len(tok) > 1 && tok[1] >= '0' && tok[1] <= '9'
}

func isValidSymbol(tok string) bool {
	if tok == "" {
		return false
	}
	for i := 0; i < len(tok); i++ {
		c := tok[i]
		if c <= 0x20 || c >= 0x7f || isDelimiter(c) || c == '\\' {
			return false
		}
	}
	return true
}

func isWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}

func isDelimiter(b byte) bool {
	return isWhitespace(b) || b == '(' || b == ')' || b == '"' || b == ';' || b == '|'
}

func syntaxErr(msg string) error {
	return z9err.New(z9err.CodeSyntaxErr, msg)
}
