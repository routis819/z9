package z9wire

import (
	"fmt"

	"github.com/routis819/z9/internal/datum"
	"github.com/routis819/z9/internal/z9err"
)

// DecodeRecord decodes a parsed datum.Value into a closed Record variant.
// Schema mismatches return CodeInvalidInput (recoverable per record).
func DecodeRecord(v datum.Value) (Record, error) {
	if v.Kind != datum.KindPair || v.Car.Kind != datum.KindSymbol {
		return Record{}, z9err.New(z9err.CodeInvalidInput, "wire record must be a tagged list")
	}
	fields := *v.Cdr
	switch v.Car.Str {
	case "res":
		r, err := decodeRes(fields)
		if err != nil {
			return Record{}, err
		}
		return Record{Tag: TagRes, Res: r}, nil
	case "span":
		s, err := decodeSpan(fields)
		if err != nil {
			return Record{}, err
		}
		return Record{Tag: TagSpan, Span: s}, nil
	case "metric":
		m, err := decodeMetric(fields)
		if err != nil {
			return Record{}, err
		}
		return Record{Tag: TagMetric, Metric: m}, nil
	case "diag":
		d, err := decodeDiag(fields)
		if err != nil {
			return Record{}, err
		}
		return Record{Tag: TagDiag, Diag: d}, nil
	default:
		return Record{}, z9err.New(z9err.CodeInvalidInput, fmt.Sprintf("unknown wire record tag %q", v.Car.Str))
	}
}

func decodeRef(alist datum.Value) (Ref, error) {
	uriVal, ok := datum.LookupAlist(alist, "uri")
	if !ok || uriVal.Kind != datum.KindString || uriVal.Str == "" {
		return Ref{}, z9err.New(z9err.CodeInvalidInput, "ref missing string 'uri'")
	}
	kindVal, ok := datum.LookupAlist(alist, "kind")
	if !ok || kindVal.Kind != datum.KindSymbol {
		return Ref{}, z9err.New(z9err.CodeInvalidInput, "ref missing symbol 'kind'")
	}
	kind, ok := ParseResKind(kindVal.Str)
	if !ok {
		return Ref{}, z9err.New(z9err.CodeInvalidInput, fmt.Sprintf("invalid ref kind %q", kindVal.Str))
	}
	ref := Ref{URI: uriVal.Str, Kind: kind}
	if revVal, ok := datum.LookupAlist(alist, "rev"); ok {
		if revVal.Kind != datum.KindInt {
			return Ref{}, z9err.New(z9err.CodeInvalidInput, "ref 'rev' must be int64")
		}
		ref.HasRev = true
		ref.Rev = revVal.Int
	}
	return ref, nil
}

func decodeLoc(alist datum.Value) (Loc, error) {
	var loc Loc
	offVal, hasOff := datum.LookupAlist(alist, "off")
	lenVal, hasLen := datum.LookupAlist(alist, "len")
	if hasOff || hasLen {
		if !hasOff || !hasLen || offVal.Kind != datum.KindInt || lenVal.Kind != datum.KindInt {
			return Loc{}, z9err.New(z9err.CodeInvalidInput, "loc byte span requires int64 'off' and 'len'")
		}
		loc.HasByteSpan = true
		loc.Offset = offVal.Int
		loc.Length = lenVal.Int
	}
	lineVal, hasLine := datum.LookupAlist(alist, "line")
	colVal, hasCol := datum.LookupAlist(alist, "col")
	if hasLine || hasCol {
		if !hasLine || !hasCol || lineVal.Kind != datum.KindInt || colVal.Kind != datum.KindInt {
			return Loc{}, z9err.New(z9err.CodeInvalidInput, "loc line/col requires int64 'line' and 'col'")
		}
		loc.HasLineCol = true
		loc.Line = lineVal.Int
		loc.Col = colVal.Int
	}
	return loc, nil
}

func decodeMeta(alist datum.Value) (Meta, error) {
	var m Meta
	if sz, ok := datum.LookupAlist(alist, "size"); ok {
		if sz.Kind != datum.KindInt {
			return Meta{}, z9err.New(z9err.CodeInvalidInput, "meta 'size' must be int64")
		}
		m.HasSize = true
		m.Size = sz.Int
	}
	if mt, ok := datum.LookupAlist(alist, "mtime"); ok {
		if mt.Kind != datum.KindInt {
			return Meta{}, z9err.New(z9err.CodeInvalidInput, "meta 'mtime' must be int64")
		}
		m.HasMtime = true
		m.MtimeNS = mt.Int
	}
	return m, nil
}

func decodeRes(fields datum.Value) (Res, error) {
	refVal, ok := datum.LookupAlist(fields, "ref")
	if !ok {
		return Res{}, z9err.New(z9err.CodeInvalidInput, "res missing 'ref' block")
	}
	ref, err := decodeRef(refVal)
	if err != nil {
		return Res{}, err
	}
	nameVal, ok := datum.LookupAlist(fields, "name")
	if !ok || nameVal.Kind != datum.KindString {
		return Res{}, z9err.New(z9err.CodeInvalidInput, "res missing string 'name'")
	}
	out := Res{Ref: ref, Name: nameVal.Str}
	if dVal, ok := datum.LookupAlist(fields, "depth"); ok {
		if dVal.Kind != datum.KindInt {
			return Res{}, z9err.New(z9err.CodeInvalidInput, "res 'depth' must be int64")
		}
		out.HasDepth = true
		out.Depth = dVal.Int
	}
	if mVal, ok := datum.LookupAlist(fields, "meta"); ok {
		m, err := decodeMeta(mVal)
		if err != nil {
			return Res{}, err
		}
		out.Meta = m
	}
	return out, nil
}

func decodeSpan(fields datum.Value) (Span, error) {
	refVal, ok := datum.LookupAlist(fields, "ref")
	if !ok {
		return Span{}, z9err.New(z9err.CodeInvalidInput, "span missing 'ref' block")
	}
	ref, err := decodeRef(refVal)
	if err != nil {
		return Span{}, err
	}
	locVal, ok := datum.LookupAlist(fields, "loc")
	if !ok {
		return Span{}, z9err.New(z9err.CodeInvalidInput, "span missing 'loc' block")
	}
	loc, err := decodeLoc(locVal)
	if err != nil {
		return Span{}, err
	}
	textVal, ok := datum.LookupAlist(fields, "text")
	if !ok || textVal.Kind != datum.KindString {
		return Span{}, z9err.New(z9err.CodeInvalidInput, "span missing string 'text'")
	}
	return Span{Ref: ref, Loc: loc, Text: textVal.Str}, nil
}

func decodeMetric(fields datum.Value) (Metric, error) {
	var m Metric
	if refVal, ok := datum.LookupAlist(fields, "ref"); ok {
		ref, err := decodeRef(refVal)
		if err != nil {
			return Metric{}, err
		}
		m.HasRef = true
		m.Ref = ref
	}
	keyVal, ok := datum.LookupAlist(fields, "key")
	if !ok || keyVal.Kind != datum.KindSymbol || keyVal.Str == "" {
		return Metric{}, z9err.New(z9err.CodeInvalidInput, "metric missing symbol 'key'")
	}
	m.Key = keyVal.Str
	val, ok := datum.LookupAlist(fields, "val")
	if !ok {
		return Metric{}, z9err.New(z9err.CodeInvalidInput, "metric missing 'val'")
	}
	switch val.Kind {
	case datum.KindInt:
		m.IsInt = true
		m.IntVal = val.Int
	case datum.KindString:
		m.StrVal = val.Str
	default:
		return Metric{}, z9err.New(z9err.CodeInvalidInput, "metric 'val' must be int64 or string")
	}
	return m, nil
}

func decodeDiag(fields datum.Value) (Diag, error) {
	sevVal, ok := datum.LookupAlist(fields, "sev")
	if !ok || sevVal.Kind != datum.KindSymbol || (sevVal.Str != string(SevErr) && sevVal.Str != string(SevWarn)) {
		return Diag{}, z9err.New(z9err.CodeInvalidInput, "diag 'sev' must be err or warn")
	}
	codeVal, ok := datum.LookupAlist(fields, "code")
	if !ok || codeVal.Kind != datum.KindSymbol || codeVal.Str == "" {
		return Diag{}, z9err.New(z9err.CodeInvalidInput, "diag missing symbol 'code'")
	}
	msgVal, ok := datum.LookupAlist(fields, "msg")
	if !ok || msgVal.Kind != datum.KindString {
		return Diag{}, z9err.New(z9err.CodeInvalidInput, "diag missing string 'msg'")
	}
	d := Diag{
		Sev:  Severity(sevVal.Str),
		Code: z9err.Code(codeVal.Str),
		Msg:  msgVal.Str,
	}
	if refVal, ok := datum.LookupAlist(fields, "ref"); ok {
		ref, err := decodeRef(refVal)
		if err != nil {
			return Diag{}, err
		}
		d.HasRef = true
		d.Ref = ref
	}
	if locVal, ok := datum.LookupAlist(fields, "loc"); ok {
		loc, err := decodeLoc(locVal)
		if err != nil {
			return Diag{}, err
		}
		d.HasLoc = true
		d.Loc = loc
	}
	return d, nil
}
