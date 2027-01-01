// Package z9wire defines passive, predefined closed record types (res, span,
// metric, diag) and zero-reflection canonical R7RS single-line encoders/decoders.
package z9wire

import (
	"strconv"

	"github.com/routis819/z9/internal/datum"
	"github.com/routis819/z9/internal/z9err"
)

type (
	Tag      uint8
	ResKind  string
	Severity string
)

const (
	TagRes Tag = iota + 1
	TagSpan
	TagMetric
	TagDiag
)

const (
	KindFile    ResKind = "file"
	KindDir     ResKind = "dir"
	KindSymlink ResKind = "symlink"
	KindStream  ResKind = "stream"
	KindProc    ResKind = "proc"
	KindMount   ResKind = "mount"
	KindUnknown ResKind = "unknown"
)

func ParseResKind(s string) (ResKind, bool) {
	switch ResKind(s) {
	case KindFile, KindDir, KindSymlink, KindStream, KindProc, KindMount, KindUnknown:
		return ResKind(s), true
	default:
		return "", false
	}
}

const (
	SevErr  Severity = "err"
	SevWarn Severity = "warn"
)

// Ref identifies a resource subject across all wire variants.
type Ref struct {
	URI    string
	Kind   ResKind
	HasRev bool
	Rev    int64
}

// Loc identifies a sub-resource byte range and/or 1-based line/column position.
type Loc struct {
	HasByteSpan bool
	Offset      int64
	Length      int64
	HasLineCol  bool
	Line        int64
	Col         int64
}

// Meta holds optional statted attributes; omitted on wire when unqueried.
type Meta struct {
	HasSize  bool
	Size     int64
	HasMtime bool
	MtimeNS  int64 // UTC Unix epoch nanoseconds
}

func (m Meta) Present() bool {
	return m.HasSize || m.HasMtime
}

type Res struct {
	Ref      Ref
	Name     string
	HasDepth bool
	Depth    int64
	Meta     Meta
}

type Span struct {
	Ref  Ref
	Loc  Loc
	Text string
}

type Metric struct {
	HasRef bool
	Ref    Ref
	Key    string
	IsInt  bool
	IntVal int64
	StrVal string
}

type Diag struct {
	Sev    Severity
	Code   z9err.Code
	HasRef bool
	Ref    Ref
	HasLoc bool
	Loc    Loc
	Msg    string
}

// Record is the closed tagged union exchanged on structured z9 pipelines.
type Record struct {
	Tag    Tag
	Res    Res
	Span   Span
	Metric Metric
	Diag   Diag
}

func appendRef(dst []byte, ref Ref) []byte {
	kind := ref.Kind
	if kind == "" {
		kind = KindUnknown
	}
	dst = append(dst, "(ref (uri . "...)
	dst = datum.AppendString(dst, ref.URI)
	dst = append(dst, ") (kind . "...)
	dst = append(dst, kind...)
	dst = append(dst, ')')
	if ref.HasRev {
		dst = append(dst, " (rev . "...)
		dst = strconv.AppendInt(dst, ref.Rev, 10)
		dst = append(dst, ')')
	}
	return append(dst, ')')
}

func appendLoc(dst []byte, loc Loc) []byte {
	dst = append(dst, "(loc"...)
	if loc.HasByteSpan {
		dst = append(dst, " (off . "...)
		dst = strconv.AppendInt(dst, loc.Offset, 10)
		dst = append(dst, ") (len . "...)
		dst = strconv.AppendInt(dst, loc.Length, 10)
		dst = append(dst, ')')
	}
	if loc.HasLineCol {
		dst = append(dst, " (line . "...)
		dst = strconv.AppendInt(dst, loc.Line, 10)
		dst = append(dst, ") (col . "...)
		dst = strconv.AppendInt(dst, loc.Col, 10)
		dst = append(dst, ')')
	}
	return append(dst, ')')
}

func appendMeta(dst []byte, m Meta) []byte {
	dst = append(dst, "(meta"...)
	if m.HasSize {
		dst = append(dst, " (size . "...)
		dst = strconv.AppendInt(dst, m.Size, 10)
		dst = append(dst, ')')
	}
	if m.HasMtime {
		dst = append(dst, " (mtime . "...)
		dst = strconv.AppendInt(dst, m.MtimeNS, 10)
		dst = append(dst, ')')
	}
	return append(dst, ')')
}

// AppendRes appends a canonical single-line LF-terminated (res ...) datum.
func AppendRes(dst []byte, r Res) []byte {
	dst = append(dst, "(res "...)
	dst = appendRef(dst, r.Ref)
	dst = append(dst, " (name . "...)
	dst = datum.AppendString(dst, r.Name)
	dst = append(dst, ')')
	if r.HasDepth {
		dst = append(dst, " (depth . "...)
		dst = strconv.AppendInt(dst, r.Depth, 10)
		dst = append(dst, ')')
	}
	if r.Meta.Present() {
		dst = append(dst, ' ')
		dst = appendMeta(dst, r.Meta)
	}
	return append(dst, ")\n"...)
}

// AppendSpan appends a canonical single-line LF-terminated (span ...) datum.
func AppendSpan(dst []byte, s Span) []byte {
	dst = append(dst, "(span "...)
	dst = appendRef(dst, s.Ref)
	dst = append(dst, ' ')
	dst = appendLoc(dst, s.Loc)
	dst = append(dst, " (text . "...)
	dst = datum.AppendString(dst, s.Text)
	return append(dst, "))\n"...)
}

// AppendMetric appends a canonical single-line LF-terminated (metric ...) datum.
func AppendMetric(dst []byte, m Metric) []byte {
	dst = append(dst, "(metric"...)
	if m.HasRef {
		dst = append(dst, ' ')
		dst = appendRef(dst, m.Ref)
	}
	dst = append(dst, " (key . "...)
	dst = append(dst, m.Key...)
	dst = append(dst, ") (val . "...)
	if m.IsInt {
		dst = strconv.AppendInt(dst, m.IntVal, 10)
	} else {
		dst = datum.AppendString(dst, m.StrVal)
	}
	return append(dst, "))\n"...)
}

// AppendDiag appends a canonical single-line LF-terminated (diag ...) datum.
func AppendDiag(dst []byte, d Diag) []byte {
	sev := d.Sev
	if sev == "" {
		sev = SevErr
	}
	code := d.Code
	if code == "" {
		code = z9err.CodeIOErr
	}
	dst = append(dst, "(diag (sev . "...)
	dst = append(dst, sev...)
	dst = append(dst, ") (code . "...)
	dst = append(dst, code...)
	dst = append(dst, ')')
	if d.HasRef {
		dst = append(dst, ' ')
		dst = appendRef(dst, d.Ref)
	}
	if d.HasLoc {
		dst = append(dst, ' ')
		dst = appendLoc(dst, d.Loc)
	}
	dst = append(dst, " (msg . "...)
	dst = datum.AppendString(dst, d.Msg)
	return append(dst, "))\n"...)
}
