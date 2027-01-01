package z9uri_test

import (
	"testing"

	"github.com/routis819/z9/internal/z9err"
	"github.com/routis819/z9/internal/z9uri"
)

func TestCanonicalURIAndPercentEncoding(t *testing.T) {
	base, err := z9uri.Parse("z9://local/work/z9/../z9/")
	if err != nil {
		t.Fatalf("Parse base: %v", err)
	}
	if base.String() != "z9://local/work/z9" {
		t.Fatalf("got %q, want z9://local/work/z9", base.String())
	}

	root, err := z9uri.Resolve(base, "../..")
	if err != nil {
		t.Fatalf("Resolve root: %v", err)
	}
	if root.String() != "z9://local/" || root.BaseName() != "/" {
		t.Fatalf("unexpected mount root: uri=%q base=%q", root.String(), root.BaseName())
	}

	if _, err := z9uri.Resolve(root, ".."); z9err.CodeOf(err) != z9err.CodeBoundaryViolation {
		t.Fatalf("expected boundary-violation escaping root, got %v", err)
	}

	if _, err := z9uri.Resolve(base, "/etc/passwd"); z9err.CodeOf(err) != z9err.CodeInvalidArg {
		t.Fatalf("expected invalid-arg on POSIX leading-slash path, got %v", err)
	}

	// Non-UTF-8 byte + '?' + '#' + '%' round-trip
	weirdName := "bad\xffname?q#frag%20"
	child, err := base.Child(weirdName)
	if err != nil {
		t.Fatalf("Child: %v", err)
	}
	wantURI := "z9://local/work/z9/bad%FFname%3Fq%23frag%2520"
	if child.String() != wantURI {
		t.Fatalf("got %q, want %q", child.String(), wantURI)
	}
	reparsed, err := z9uri.Parse(child.String())
	if err != nil {
		t.Fatalf("reparse: %v", err)
	}
	if reparsed.BaseName() != weirdName {
		t.Fatalf("basename mismatch: got %x, want %x", reparsed.BaseName(), weirdName)
	}
}
