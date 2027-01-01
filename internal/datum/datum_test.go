package datum_test

import (
	"io"
	"testing"
	"time"

	"github.com/routis819/z9/internal/datum"
	"github.com/routis819/z9/internal/z9err"
)

func TestLookaheadFreeStreamingCompletion(t *testing.T) {
	pr, pw := io.Pipe()
	defer pr.Close()
	defer pw.Close()

	rd := datum.NewReader(pr)
	done := make(chan datum.Value, 1)
	errCh := make(chan error, 1)

	go func() {
		v, err := rd.Next()
		if err != nil {
			errCh <- err
			return
		}
		done <- v
	}()

	// Write a complete top-level list WITHOUT trailing newline or EOF.
	if _, err := pw.Write([]byte(`(res (name . "main.go"))`)); err != nil {
		t.Fatalf("pipe write: %v", err)
	}

	select {
	case err := <-errCh:
		t.Fatalf("unexpected reader error: %v", err)
	case v := <-done:
		nameVal, ok := datum.LookupAlist(*v.Cdr, "name")
		if !ok || nameVal.Str != "main.go" {
			t.Fatalf("unexpected decoded datum: %+v", v)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("Reader.Next blocked waiting for lookahead byte after closing ')'")
	}
}

func TestStringEscapesAndComments(t *testing.T) {
	raw := "line1\nline2\t\"quote\"\\slash\x00\x1b\x7f\xff"
	encoded := string(datum.AppendString(nil, raw))
	want := `"line1\nline2\t\"quote\"\\slash\x0;\x1b;\x7f;\xff;"`
	if encoded != want {
		t.Fatalf("AppendString mismatch:\n got: %s\nwant: %s", encoded, want)
	}

	src := "; leading comment\n#| outer #| nested |# comment |#\n#; (discarded 123)\n" + encoded
	v, err := datum.ParseSingle(src)
	if err != nil {
		t.Fatalf("ParseSingle failed: %v", err)
	}
	if v.Kind != datum.KindString || v.Str != raw {
		t.Fatalf("round-trip mismatch:\n got: %x\nwant: %x", v.Str, raw)
	}
}

func TestExcludedSyntaxRejected(t *testing.T) {
	cases := []string{
		`#0=(a . #0#)`,
		`#(1 2 3)`,
		`'quoted`,
		"`quasiquoted",
		`,unquoted`,
		`3.14`,
		`"unterminated`,
		`(unclosed`,
		`"\x1b"`, // missing R7RS trailing semicolon
	}
	for _, tc := range cases {
		_, err := datum.ParseSingle(tc)
		if err == nil {
			t.Errorf("expected syntax error for %q, got nil", tc)
			continue
		}
		if got := z9err.CodeOf(err); got != z9err.CodeSyntaxErr {
			t.Errorf("for %q: got code %q, want %q", tc, got, z9err.CodeSyntaxErr)
		}
	}
}
