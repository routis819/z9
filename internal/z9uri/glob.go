package z9uri

import (
	"unicode/utf8"

	"github.com/routis819/z9/internal/z9err"
)

// ValidateGlob checks that pattern has valid glob syntax ('*', '?', '[...]', '\x')
// at predicate compilation time before traversal starts.
func ValidateGlob(pattern string) error {
	_, err := matchGlobRunes(pattern, "", true)
	return err
}

// MatchGlob performs deterministic, OS-independent glob matching against a single name.
func MatchGlob(pattern, name string) (bool, error) {
	return matchGlobRunes(pattern, name, false)
}

func matchGlobRunes(pattern, name string, validateOnly bool) (bool, error) {
	if validateOnly {
		for i := 0; i < len(pattern); {
			r, w := utf8.DecodeRuneInString(pattern[i:])
			i += w
			switch r {
			case '\\':
				if i >= len(pattern) {
					return false, z9err.New(z9err.CodeInvalidArg, "trailing backslash in glob pattern")
				}
				_, ew := utf8.DecodeRuneInString(pattern[i:])
				i += ew
			case '[':
				next, _, err := consumeCharClass(pattern, i, 0, true)
				if err != nil {
					return false, err
				}
				i = next
			}
		}
		return true, nil
	}

	px, nx := 0, 0
	nextPx, nextNx := 0, 0
	hasStar := false

	for px < len(pattern) || nx < len(name) {
		if px < len(pattern) {
			pr, pw := utf8.DecodeRuneInString(pattern[px:])
			switch pr {
			case '*':
				hasStar = true
				nextPx = px
				nextNx = nx + runeWidthAt(name, nx)
				px += pw
				continue
			case '?':
				if nx < len(name) {
					px += pw
					nx += runeWidthAt(name, nx)
					continue
				}
			case '[':
				if nx < len(name) {
					nr, nw := utf8.DecodeRuneInString(name[nx:])
					endPx, matched, err := consumeCharClass(pattern, px+pw, nr, false)
					if err != nil {
						return false, err
					}
					if matched {
						px = endPx
						nx += nw
						continue
					}
				} else {
					if _, _, err := consumeCharClass(pattern, px+pw, 0, true); err != nil {
						return false, err
					}
				}
			case '\\':
				px += pw
				if px >= len(pattern) {
					return false, z9err.New(z9err.CodeInvalidArg, "trailing backslash in glob pattern")
				}
				er, ew := utf8.DecodeRuneInString(pattern[px:])
				if nx < len(name) {
					nr, nw := utf8.DecodeRuneInString(name[nx:])
					if er == nr {
						px += ew
						nx += nw
						continue
					}
				}
			default:
				if nx < len(name) {
					nr, nw := utf8.DecodeRuneInString(name[nx:])
					if pr == nr {
						px += pw
						nx += nw
						continue
					}
				}
			}
		}

		if hasStar && nextNx <= len(name) && nextNx > 0 {
			px = nextPx
			nx = nextNx
			continue
		}
		return false, nil
	}
	return true, nil
}

func runeWidthAt(s string, idx int) int {
	if idx >= len(s) {
		return 1
	}
	_, w := utf8.DecodeRuneInString(s[idx:])
	return w
}

func consumeCharClass(pattern string, i int, target rune, syntaxOnly bool) (int, bool, error) {
	if i >= len(pattern) {
		return 0, false, z9err.New(z9err.CodeInvalidArg, "unclosed '[' in glob pattern")
	}
	negated := false
	if pattern[i] == '!' || pattern[i] == '^' {
		negated = true
		i++
	}
	matched := false
	first := true
	for i < len(pattern) {
		r, w := utf8.DecodeRuneInString(pattern[i:])
		if r == ']' && !first {
			if syntaxOnly {
				return i + w, false, nil
			}
			if negated {
				matched = !matched
			}
			return i + w, matched, nil
		}
		first = false
		i += w
		if r == '\\' {
			if i >= len(pattern) {
				return 0, false, z9err.New(z9err.CodeInvalidArg, "unclosed '[' escape in glob pattern")
			}
			r, w = utf8.DecodeRuneInString(pattern[i:])
			i += w
		}
		hi := r
		if i < len(pattern) && pattern[i] == '-' && i+1 < len(pattern) && pattern[i+1] != ']' {
			i++ // consume '-'
			hr, hw := utf8.DecodeRuneInString(pattern[i:])
			i += hw
			if hr == '\\' {
				if i >= len(pattern) {
					return 0, false, z9err.New(z9err.CodeInvalidArg, "unclosed range escape in glob pattern")
				}
				hr, hw = utf8.DecodeRuneInString(pattern[i:])
				i += hw
			}
			if hr < r {
				return 0, false, z9err.New(z9err.CodeInvalidArg, "inverted character range in glob pattern")
			}
			hi = hr
		}
		if !syntaxOnly && target >= r && target <= hi {
			matched = true
		}
	}
	return 0, false, z9err.New(z9err.CodeInvalidArg, "unclosed '[' in glob pattern")
}
