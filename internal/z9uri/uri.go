// Package z9uri implements canonical z9:// URI parsing, root-bounded relative
// path resolution, RFC 3986 percent-encoding of arbitrary path bytes, and
// platform-independent glob matching without host OS path dependencies.
package z9uri

import (
	"strings"

	"github.com/routis819/z9/internal/z9err"
)

const schemePrefix = "z9://"

// URI is an immutable, canonical absolute z9:// resource identifier.
// Authorities represent logical per-process namespace mount bindings.
type URI struct {
	authority string
	segments  []string // decoded raw byte segments; empty slice denotes mount root
}

// New constructs a canonical URI from a logical mount authority and decoded path segments.
func New(authority string, segments ...string) (URI, error) {
	if !isValidAuthority(authority) {
		return URI{}, z9err.New(z9err.CodeInvalidArg, "invalid z9:// mount authority")
	}
	clean := make([]string, 0, len(segments))
	for _, seg := range segments {
		if seg == "" || seg == "." || seg == ".." || strings.IndexByte(seg, '/') >= 0 {
			return URI{}, z9err.New(z9err.CodeInvalidArg, "invalid URI path segment")
		}
		clean = append(clean, seg)
	}
	return URI{authority: authority, segments: clean}, nil
}

// Parse parses and normalizes an absolute z9:// URI.
// Dot-segments are resolved; '..' escaping above the mount root fails with CodeBoundaryViolation.
func Parse(raw string) (URI, error) {
	if !strings.HasPrefix(raw, schemePrefix) {
		return URI{}, z9err.New(z9err.CodeInvalidArg, "URI must start with z9://")
	}
	rest := raw[len(schemePrefix):]
	// Reject unencoded '?' or '#' ambiguity on raw URI strings.
	if strings.IndexAny(rest, "?#") >= 0 {
		return URI{}, z9err.New(z9err.CodeInvalidArg, "z9:// URI must percent-encode '?' and '#'")
	}

	var auth, rawPath string
	if slash := strings.IndexByte(rest, '/'); slash >= 0 {
		auth = rest[:slash]
		rawPath = rest[slash+1:]
	} else {
		auth = rest
		rawPath = ""
	}
	if !isValidAuthority(auth) {
		return URI{}, z9err.New(z9err.CodeInvalidArg, "invalid z9:// mount authority")
	}

	var stack []string
	if rawPath != "" {
		parts := strings.Split(rawPath, "/")
		for _, p := range parts {
			if p == "" || p == "." {
				continue
			}
			dec, err := percentDecode(p)
			if err != nil {
				return URI{}, err
			}
			if strings.IndexByte(dec, '/') >= 0 {
				return URI{}, z9err.New(z9err.CodeInvalidArg, "encoded slash '%2F' is forbidden in z9:// segment")
			}
			if dec == "." {
				continue
			}
			if dec == ".." {
				if len(stack) == 0 {
					return URI{}, z9err.New(z9err.CodeBoundaryViolation, "path escapes above z9:// mount authority root")
				}
				stack = stack[:len(stack)-1]
				continue
			}
			stack = append(stack, dec)
		}
	}
	return URI{authority: auth, segments: stack}, nil
}

// Resolve resolves input (either an absolute z9:// URI or a relative slash-delimited path)
// against base. Leading-slash POSIX paths (e.g. "/etc") are rejected to prevent host path confusion.
func Resolve(base URI, input string) (URI, error) {
	if !base.IsValid() {
		return URI{}, z9err.New(z9err.CodeInvalidArg, "invalid base working URI")
	}
	if input == "" {
		return URI{}, z9err.New(z9err.CodeInvalidArg, "empty resource path")
	}
	if strings.HasPrefix(input, schemePrefix) {
		return Parse(input)
	}
	if strings.HasPrefix(input, "/") {
		return URI{}, z9err.New(z9err.CodeInvalidArg, "POSIX root-relative path is not allowed; use z9:// URI or relative path")
	}

	stack := make([]string, len(base.segments))
	copy(stack, base.segments)

	for _, part := range strings.Split(input, "/") {
		if part == "" || part == "." {
			continue
		}
		if part == ".." {
			if len(stack) == 0 {
				return URI{}, z9err.New(z9err.CodeBoundaryViolation, "relative path escapes above z9:// mount authority root")
			}
			stack = stack[:len(stack)-1]
			continue
		}
		stack = append(stack, part)
	}
	return URI{authority: base.authority, segments: stack}, nil
}

func (u URI) IsValid() bool {
	return u.authority != ""
}

func (u URI) Authority() string {
	return u.authority
}

// Segments returns a copy of the decoded path segments.
func (u URI) Segments() []string {
	if len(u.segments) == 0 {
		return nil
	}
	out := make([]string, len(u.segments))
	copy(out, u.segments)
	return out
}

// BaseName returns the decoded basename of the URI, or "/" for a mount root.
func (u URI) BaseName() string {
	if len(u.segments) == 0 {
		return "/"
	}
	return u.segments[len(u.segments)-1]
}

// Child appends a single decoded entry name to u.
func (u URI) Child(name string) (URI, error) {
	if !u.IsValid() {
		return URI{}, z9err.New(z9err.CodeInvalidArg, "invalid parent URI")
	}
	if name == "" || name == "." || name == ".." || strings.IndexByte(name, '/') >= 0 {
		return URI{}, z9err.New(z9err.CodeInvalidArg, "invalid child entry name")
	}
	next := make([]string, len(u.segments)+1)
	copy(next, u.segments)
	next[len(u.segments)] = name
	return URI{authority: u.authority, segments: next}, nil
}

// Covers reports whether u is equal to or an ancestor directory of other within the same authority.
func (u URI) Covers(other URI) bool {
	if !u.IsValid() || u.authority != other.authority || len(u.segments) > len(other.segments) {
		return false
	}
	for i := range u.segments {
		if u.segments[i] != other.segments[i] {
			return false
		}
	}
	return true
}

// String renders the normalized canonical z9:// URI using RFC 3986 percent-encoding.
// Mount roots render with a trailing slash ("z9://local/"); non-root paths omit trailing slashes.
func (u URI) String() string {
	if !u.IsValid() {
		return ""
	}
	if len(u.segments) == 0 {
		return schemePrefix + u.authority + "/"
	}
	var b strings.Builder
	b.Grow(len(schemePrefix) + len(u.authority) + len(u.segments)*12)
	b.WriteString(schemePrefix)
	b.WriteString(u.authority)
	for _, seg := range u.segments {
		b.WriteByte('/')
		appendPercentEncoded(&b, seg)
	}
	return b.String()
}

func isValidAuthority(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isAlpha := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		isDigit := c >= '0' && c <= '9'
		if !isAlpha && !isDigit && c != '-' && c != '_' && c != '.' {
			return false
		}
	}
	return true
}

const upperHex = "0123456789ABCDEF"

func isUnreserved(c byte) bool {
	return (c >= 'A' && c <= 'Z') ||
		(c >= 'a' && c <= 'z') ||
		(c >= '0' && c <= '9') ||
		c == '-' || c == '.' || c == '_' || c == '~'
}

func appendPercentEncoded(b *strings.Builder, seg string) {
	for i := 0; i < len(seg); i++ {
		c := seg[i]
		if isUnreserved(c) {
			b.WriteByte(c)
		} else {
			b.WriteByte('%')
			b.WriteByte(upperHex[c>>4])
			b.WriteByte(upperHex[c&0x0F])
		}
	}
}

func percentDecode(s string) (string, error) {
	if strings.IndexByte(s, '%') < 0 {
		return s, nil
	}
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] != '%' {
			out = append(out, s[i])
			continue
		}
		if i+2 >= len(s) {
			return "", z9err.New(z9err.CodeInvalidArg, "truncated percent-encoding in URI")
		}
		hi, ok1 := fromHex(s[i+1])
		lo, ok2 := fromHex(s[i+2])
		if !ok1 || !ok2 {
			return "", z9err.New(z9err.CodeInvalidArg, "invalid hex digit in URI percent-encoding")
		}
		out = append(out, (hi<<4)|lo)
		i += 2
	}
	return string(out), nil
}

func fromHex(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	default:
		return 0, false
	}
}
