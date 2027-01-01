package z9uri_test

import (
	"testing"

	"github.com/routis819/z9/internal/z9err"
	"github.com/routis819/z9/internal/z9uri"
)

func TestPlatformIndependentGlob(t *testing.T) {
	ok, err := z9uri.MatchGlob("*.go", "main.go")
	if err != nil || !ok {
		t.Fatalf("expected *.go to match main.go: ok=%v err=%v", ok, err)
	}
	ok, err = z9uri.MatchGlob("[!._]*.zig", ".hidden.zig")
	if err != nil || ok {
		t.Fatalf("expected negated class not to match .hidden.zig")
	}
	if err := z9uri.ValidateGlob("[unclosed"); z9err.CodeOf(err) != z9err.CodeInvalidArg {
		t.Fatalf("expected invalid-arg for unclosed bracket, got %v", err)
	}
}
