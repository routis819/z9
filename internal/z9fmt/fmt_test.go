package z9fmt_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/routis819/z9/internal/z9fmt"
	"github.com/routis819/z9/internal/z9stream"
)

func TestZ9FmtModesAndTwoTierErrorModel(t *testing.T) {
	stream := strings.Join([]string{
		`(res (ref (uri . "z9://local/work/main.go") (kind . file)) (name . "main.go") (depth . 1) (meta (size . 412) (mtime . 1767225600000000000)))`,
		`(span (ref (uri . "z9://local/work/main.go") (kind . file)) (loc (line . 14) (col . 6)) (text . "func main() {"))`,
		`(metric (ref (uri . "z9://local/work") (kind . dir)) (key . files) (val . 3))`,
		`(diag (sev . warn) (code . perm-denied) (ref (uri . "z9://local/work/secret") (kind . dir)) (msg . "skipped"))`,
	}, "\n") + "\n"

	// 1) Plain mode
	{
		var out, errBuf bytes.Buffer
		code := z9fmt.Run(nil, strings.NewReader(stream), z9stream.NewBatchWriter(&out, nil), z9stream.NewBatchWriter(&errBuf, nil))
		if code != z9fmt.ExitOK {
			t.Fatalf("plain mode exit %d: %s", code, errBuf.String())
		}
		want := strings.Join([]string{
			`z9://local/work/main.go`,
			`z9://local/work/main.go:14:6: func main() {`,
			"files\t3\tz9://local/work",
			`[warn:perm-denied] z9://local/work/secret: skipped`,
		}, "\n") + "\n"
		if out.String() != want {
			t.Fatalf("plain output mismatch:\n--- got ---\n%s--- want ---\n%s", out.String(), want)
		}
	}

	// 2) Table mode (strictly UTC RFC3339)
	{
		var out, errBuf bytes.Buffer
		code := z9fmt.Run([]string{"-table"}, strings.NewReader(stream), z9stream.NewBatchWriter(&out, nil), z9stream.NewBatchWriter(&errBuf, nil))
		if code != z9fmt.ExitOK {
			t.Fatalf("table mode exit %d: %s", code, errBuf.String())
		}
		if !strings.Contains(out.String(), "2026-01-01T00:00:00Z") {
			t.Fatalf("expected UTC RFC3339 timestamp in table output:\n%s", out.String())
		}
	}

	// 3) -0 NUL-delimited mode
	{
		var out, errBuf bytes.Buffer
		in := `(res (ref (uri . "z9://local/a") (kind . file)) (name . "a") (depth . 0))` + "\n"
		code := z9fmt.Run([]string{"-0"}, strings.NewReader(in), z9stream.NewBatchWriter(&out, nil), z9stream.NewBatchWriter(&errBuf, nil))
		if code != z9fmt.ExitOK || out.String() != "z9://local/a\x00" {
			t.Fatalf("-0 output mismatch: code=%d bytes=%q", code, out.String())
		}
	}

	// 4) Recoverable schema mismatch (exit 1, continues processing valid records)
	{
		var out, errBuf bytes.Buffer
		in := "42\n" + `(res (ref (uri . "z9://local/ok") (kind . file)) (name . "ok") (depth . 0))` + "\n"
		code := z9fmt.Run(nil, strings.NewReader(in), z9stream.NewBatchWriter(&out, nil), z9stream.NewBatchWriter(&errBuf, nil))
		if code != z9fmt.ExitPartialError {
			t.Fatalf("expected ExitPartialError (1) on schema error, got %d", code)
		}
		if out.String() != "z9://local/ok\n" || !strings.Contains(errBuf.String(), "(code . invalid-input)") {
			t.Fatalf("unexpected recovery output: out=%q err=%q", out.String(), errBuf.String())
		}
	}

	// 5) Fatal lexical framing error (exit 2 immediately)
	{
		var out, errBuf bytes.Buffer
		code := z9fmt.Run(nil, strings.NewReader(`(res "unterminated`), z9stream.NewBatchWriter(&out, nil), z9stream.NewBatchWriter(&errBuf, nil))
		if code != z9fmt.ExitUsageError || !strings.Contains(errBuf.String(), "(code . syntax-err)") {
			t.Fatalf("expected ExitUsageError (2) + syntax-err, got code=%d err=%q", code, errBuf.String())
		}
	}
}
