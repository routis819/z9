// Package z9fmt implements the standalone z9wire-to-stdio presentation sink
// without isatty branching or host VFS coupling.
package z9fmt

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/routis819/z9/internal/datum"
	"github.com/routis819/z9/internal/z9err"
	"github.com/routis819/z9/internal/z9stream"
	"github.com/routis819/z9/internal/z9wire"
)

type ExitCode int

const (
	ExitOK           ExitCode = 0
	ExitPartialError ExitCode = 1
	ExitUsageError   ExitCode = 2
)

// Run streams z9wire records from stdin and renders formatted output to stdout.
// Lexical framing errors abort immediately with code 2; schema errors emit a diag
// on stderr, skip the record, and finish with code 1.
func Run(
	argv []string,
	stdin io.Reader,
	stdout z9stream.FlushWriter,
	stderr z9stream.FlushWriter,
) ExitCode {
	fs := flag.NewFlagSet("z9fmt", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	tableMode := fs.Bool("table", false, "render structured columns (KIND, SIZE, MTIME, URI)")
	nulMode := fs.Bool("0", false, "emit NUL-delimited URIs for host interop")

	if err := fs.Parse(argv); err != nil {
		emitDiag(stderr, z9err.CodeInvalidArg, err.Error())
		return ExitUsageError
	}
	if fs.NArg() > 0 {
		emitDiag(stderr, z9err.CodeInvalidArg, "z9fmt does not accept positional arguments")
		return ExitUsageError
	}
	if *tableMode && *nulMode {
		emitDiag(stderr, z9err.CodeInvalidArg, "-table and -0 cannot be combined")
		return ExitUsageError
	}

	dr := datum.NewReader(stdin)
	hadPartialErr := false
	wroteHeader := false
	var buf []byte

	for {
		val, err := dr.Next()
		if err != nil {
			if err == io.EOF {
				break
			}
			// Lexical / framing error corrupts the remainder of the stream -> exit 2.
			emitDiag(stderr, z9err.CodeOf(err), err.Error())
			_ = stdout.Flush()
			return ExitUsageError
		}

		rec, err := z9wire.DecodeRecord(val)
		if err != nil {
			hadPartialErr = true
			emitDiag(stderr, z9err.CodeOf(err), err.Error())
			continue
		}

		buf = buf[:0]
		switch {
		case *nulMode:
			uri := recordURI(rec)
			if uri == "" {
				continue
			}
			buf = append(buf, uri...)
			buf = append(buf, 0)

		case *tableMode:
			if !wroteHeader {
				wroteHeader = true
				header := fmt.Sprintf("%-8s %12s %-25s %s\n", "KIND", "SIZE", "MTIME", "URI")
				if wErr := stdout.WriteLine([]byte(header)); wErr != nil {
					return handleWriteErr(wErr, stderr, hadPartialErr)
				}
			}
			buf = appendTableRow(buf, rec)

		default:
			buf = appendPlainLine(buf, rec)
		}

		if len(buf) > 0 {
			if wErr := stdout.WriteLine(buf); wErr != nil {
				return handleWriteErr(wErr, stderr, hadPartialErr)
			}
			if wErr := stdout.Flush(); wErr != nil {
				return handleWriteErr(wErr, stderr, hadPartialErr)
			}
		}
	}

	if wErr := stdout.Flush(); wErr != nil {
		return handleWriteErr(wErr, stderr, hadPartialErr)
	}
	if hadPartialErr {
		return ExitPartialError
	}
	return ExitOK
}

func handleWriteErr(err error, stderr z9stream.FlushWriter, hadPartialErr bool) ExitCode {
	if errors.Is(err, z9stream.ErrDownstreamClosed) {
		if hadPartialErr {
			return ExitPartialError
		}
		return ExitOK
	}
	emitDiag(stderr, z9err.CodeIOErr, err.Error())
	return ExitPartialError
}

func recordURI(rec z9wire.Record) string {
	switch rec.Tag {
	case z9wire.TagRes:
		return rec.Res.Ref.URI
	case z9wire.TagSpan:
		return rec.Span.Ref.URI
	case z9wire.TagMetric:
		if rec.Metric.HasRef {
			return rec.Metric.Ref.URI
		}
	case z9wire.TagDiag:
		if rec.Diag.HasRef {
			return rec.Diag.Ref.URI
		}
	}
	return ""
}

func appendPlainLine(dst []byte, rec z9wire.Record) []byte {
	switch rec.Tag {
	case z9wire.TagRes:
		dst = append(dst, rec.Res.Ref.URI...)
		return append(dst, '\n')

	case z9wire.TagSpan:
		dst = append(dst, rec.Span.Ref.URI...)
		if rec.Span.Loc.HasLineCol {
			dst = append(dst, ':')
			dst = strconv.AppendInt(dst, rec.Span.Loc.Line, 10)
			dst = append(dst, ':')
			dst = strconv.AppendInt(dst, rec.Span.Loc.Col, 10)
		} else if rec.Span.Loc.HasByteSpan {
			dst = append(dst, ":@"...)
			dst = strconv.AppendInt(dst, rec.Span.Loc.Offset, 10)
			dst = append(dst, '+')
			dst = strconv.AppendInt(dst, rec.Span.Loc.Length, 10)
		}
		dst = append(dst, ": "...)
		dst = append(dst, rec.Span.Text...)
		return append(dst, '\n')

	case z9wire.TagMetric:
		dst = append(dst, rec.Metric.Key...)
		dst = append(dst, '\t')
		if rec.Metric.IsInt {
			dst = strconv.AppendInt(dst, rec.Metric.IntVal, 10)
		} else {
			dst = append(dst, rec.Metric.StrVal...)
		}
		if rec.Metric.HasRef {
			dst = append(dst, '\t')
			dst = append(dst, rec.Metric.Ref.URI...)
		}
		return append(dst, '\n')

	case z9wire.TagDiag:
		dst = append(dst, '[')
		dst = append(dst, rec.Diag.Sev...)
		dst = append(dst, ':')
		dst = append(dst, rec.Diag.Code...)
		dst = append(dst, "] "...)
		if rec.Diag.HasRef {
			dst = append(dst, rec.Diag.Ref.URI...)
			dst = append(dst, ": "...)
		}
		dst = append(dst, rec.Diag.Msg...)
		return append(dst, '\n')
	}
	return dst
}

func appendTableRow(dst []byte, rec z9wire.Record) []byte {
	switch rec.Tag {
	case z9wire.TagRes:
		r := rec.Res
		sizeStr := "-"
		if r.Meta.HasSize {
			sizeStr = strconv.FormatInt(r.Meta.Size, 10)
		}
		mtimeStr := "-"
		if r.Meta.HasMtime {
			// Strictly UTC formatting so time.Local / host tzdata is never accessed.
			mtimeStr = time.Unix(0, r.Meta.MtimeNS).UTC().Format(time.RFC3339)
		}
		return fmt.Appendf(dst, "%-8s %12s %-25s %s\n", r.Ref.Kind, sizeStr, mtimeStr, r.Ref.URI)
	default:
		return appendPlainLine(dst, rec)
	}
}

func emitDiag(stderr z9stream.FlushWriter, code z9err.Code, msg string) {
	var buf [256]byte
	line := z9wire.AppendDiag(buf[:0], z9wire.Diag{
		Sev:  z9wire.SevErr,
		Code: code,
		Msg:  msg,
	})
	_ = stderr.WriteLine(line)
	_ = stderr.Flush()
}
