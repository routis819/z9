package find_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/routis819/z9/internal/find"
	"github.com/routis819/z9/internal/z9ro/memro"
	"github.com/routis819/z9/internal/z9stream"
	"github.com/routis819/z9/internal/z9uri"
)

func mustURI(t *testing.T, raw string) z9uri.URI {
	t.Helper()
	u, err := z9uri.Parse(raw)
	if err != nil {
		t.Fatalf("Parse(%q): %v", raw, err)
	}
	return u
}

func TestGoldenScenarioDefaultAndStatModes(t *testing.T) {
	env := find.Env{
		WorkingURI: mustURI(t, "z9://local/work"),
		NowUTCNS:   1767268600000000000,
	}

	// 1) Default mode: zero Stat operations, omits (meta ...)
	{
		sess := memro.OpenSession(memro.DefaultDemoNamespace(), memro.Options{ChunkSize: 2})
		defer sess.Close()

		var outBuf, errBuf bytes.Buffer
		code := find.Run(
			context.Background(),
			env,
			sess,
			[]string{
				"-max-depth", "2",
				"-prune", `(and (kind dir) (= name ".git"))`,
				"-match", `(and (kind file) (glob name "*.go"))`,
				"./proj", "./build.go",
			},
			z9stream.NewBatchWriter(&outBuf, nil),
			z9stream.NewBatchWriter(&errBuf, nil),
		)

		if code != find.ExitPartialError {
			t.Fatalf("got exit code %d, want %d (stderr=%s)", code, find.ExitPartialError, errBuf.String())
		}
		if stats := sess.Stats(); stats.StatOps.Load() != 0 {
			t.Fatalf("expected 0 OpStat calls in default mode, got %d", stats.StatOps.Load())
		}
		if leak := sess.ActiveFidCount(); leak != 0 {
			t.Fatalf("leaked %d active fids", leak)
		}

		wantOut := strings.Join([]string{
			`(res (ref (uri . "z9://local/work/build.go") (kind . file)) (name . "build.go") (depth . 0))`,
			`(res (ref (uri . "z9://local/work/proj/main.go") (kind . file)) (name . "main.go") (depth . 1))`,
			`(res (ref (uri . "z9://local/work/proj/internal/empty.go") (kind . file)) (name . "empty.go") (depth . 2))`,
		}, "\n") + "\n"
		if outBuf.String() != wantOut {
			t.Fatalf("default stdout mismatch:\n--- got ---\n%s--- want ---\n%s", outBuf.String(), wantOut)
		}

		wantErr := `(diag (sev . err) (code . perm-denied) (ref (uri . "z9://local/work/proj/secret") (kind . dir)) (msg . "open directory: permission denied"))` + "\n"
		if errBuf.String() != wantErr {
			t.Fatalf("default stderr mismatch:\n--- got ---\n%s--- want ---\n%s", errBuf.String(), wantErr)
		}
	}

	// 2) -stat mode: populates (meta ...) including verified (size . 0) on empty.go
	{
		sess := memro.OpenSession(memro.DefaultDemoNamespace(), memro.Options{ChunkSize: 2})
		defer sess.Close()

		var outBuf, errBuf bytes.Buffer
		code := find.Run(
			context.Background(),
			env,
			sess,
			[]string{
				"-stat",
				"-max-depth", "2",
				"-prune", `(and (kind dir) (= name ".git"))`,
				"-match", `(and (kind file) (glob name "*.go"))`,
				"./proj", "./build.go",
			},
			z9stream.NewBatchWriter(&outBuf, nil),
			z9stream.NewBatchWriter(&errBuf, nil),
		)

		if code != find.ExitPartialError {
			t.Fatalf("got exit code %d, want %d", code, find.ExitPartialError)
		}
		if stats := sess.Stats(); stats.StatOps.Load() == 0 {
			t.Fatal("expected OpStat calls when -stat is enabled")
		}
		if leak := sess.ActiveFidCount(); leak != 0 {
			t.Fatalf("leaked %d active fids", leak)
		}

		wantOut := strings.Join([]string{
			`(res (ref (uri . "z9://local/work/build.go") (kind . file)) (name . "build.go") (depth . 0) (meta (size . 320) (mtime . 1767268100000000000)))`,
			`(res (ref (uri . "z9://local/work/proj/main.go") (kind . file)) (name . "main.go") (depth . 1) (meta (size . 412) (mtime . 1767268240000000000)))`,
			`(res (ref (uri . "z9://local/work/proj/internal/empty.go") (kind . file)) (name . "empty.go") (depth . 2) (meta (size . 0) (mtime . 1767268560123456789)))`,
		}, "\n") + "\n"
		if outBuf.String() != wantOut {
			t.Fatalf("-stat stdout mismatch:\n--- got ---\n%s--- want ---\n%s", outBuf.String(), wantOut)
		}
	}
}

func TestDurationConstantFoldingAndAutoStat(t *testing.T) {
	// Anchor at 1767268600s; empty.go is 1767268560.123456789s (~39.87s ago), main.go is 360s ago.
	env := find.Env{
		WorkingURI: mustURI(t, "z9://local/work"),
		NowUTCNS:   1767268600000000000,
	}
	sess := memro.OpenSession(memro.DefaultDemoNamespace(), memro.Options{})
	defer sess.Close()

	var outBuf, errBuf bytes.Buffer
	code := find.Run(
		context.Background(),
		env,
		sess,
		[]string{
			"-kinds", "file",
			"-prune", `(= name "secret")`,
			"-match", `(mtime-within (min 1))`,
			"./proj",
		},
		z9stream.NewBatchWriter(&outBuf, nil),
		z9stream.NewBatchWriter(&errBuf, nil),
	)
	if code != find.ExitOK {
		t.Fatalf("expected ExitOK, got %d (stderr=%s)", code, errBuf.String())
	}
	lines := strings.Split(strings.TrimSpace(outBuf.String()), "\n")
	if len(lines) != 2 { // empty.go and deep/ignored.go (1767268600s)
		t.Fatalf("expected 2 recent files, got %d:\n%s", len(lines), outBuf.String())
	}
}

func TestPostOrderAndLowFidDeepTreeNoDeadlock(t *testing.T) {
	// Build a 15-level deep tree with sibling branches at every depth, exercising MaxInFlight=2.
	cur := memro.Dir(memro.Entry("leaf.txt", memro.File(10, 100)))
	for d := 14; d >= 0; d-- {
		cur = memro.Dir(
			memro.Entry(fmt.Sprintf("sib_%02d.txt", d), memro.File(1, 100)),
			memro.Entry(fmt.Sprintf("d_%02d", d), cur),
		)
	}
	ns := memro.NewNamespace()
	ns.Mount("local", cur)

	sess := memro.OpenSession(ns, memro.Options{ChunkSize: 1})
	defer sess.Close()

	env := find.Env{
		WorkingURI:  mustURI(t, "z9://local/"),
		MaxInFlight: 2,
	}
	var outBuf, errBuf bytes.Buffer
	code := find.Run(
		context.Background(),
		env,
		sess,
		[]string{"-order", "post", "."},
		z9stream.NewBatchWriter(&outBuf, nil),
		z9stream.NewBatchWriter(&errBuf, nil),
	)
	if code != find.ExitOK {
		t.Fatalf("deep post-order failed with code %d: %s", code, errBuf.String())
	}
	if leak := sess.ActiveFidCount(); leak != 0 {
		t.Fatalf("leaked %d fids", leak)
	}
	lines := strings.Split(strings.TrimSpace(outBuf.String()), "\n")
	// In post-order, the root directory z9://local/ MUST appear on the very last line!
	last := lines[len(lines)-1]
	if !strings.Contains(last, `(uri . "z9://local/")`) || !strings.Contains(last, `(name . "/")`) {
		t.Fatalf("expected mount root last in post-order, got: %s", last)
	}
}

func TestOneFSMountBoundary(t *testing.T) {
	subMount := memro.Dir(memro.Entry("remote_secret.go", memro.File(50, 100)))
	subMount.Mount = 99

	ns := memro.NewNamespace()
	ns.Mount("local", memro.Dir(
		memro.Entry("local.go", memro.File(10, 100)),
		memro.Entry("submnt", subMount),
	))

	sess := memro.OpenSession(ns, memro.Options{})
	defer sess.Close()

	env := find.Env{WorkingURI: mustURI(t, "z9://local/")}
	var outBuf, errBuf bytes.Buffer
	code := find.Run(
		context.Background(),
		env,
		sess,
		[]string{"-one-fs", "."},
		z9stream.NewBatchWriter(&outBuf, nil),
		z9stream.NewBatchWriter(&errBuf, nil),
	)
	if code != find.ExitOK {
		t.Fatalf("unexpected code %d: %s", code, errBuf.String())
	}
	if strings.Contains(outBuf.String(), "remote_secret.go") {
		t.Fatalf("-one-fs crossed into foreign mount:\n%s", outBuf.String())
	}
	if !strings.Contains(outBuf.String(), `"z9://local/submnt"`) {
		t.Fatalf("expected mountpoint directory entry itself to be visited:\n%s", outBuf.String())
	}
}

func TestDownstreamBackpressureCancelsTraversal(t *testing.T) {
	// Build 200 nested directories so an uncanceled traversal would execute 200+ OpenRead/ReadDir ops.
	cur := memro.Dir(memro.Entry("end.txt", memro.File(1, 1)))
	for i := 199; i >= 0; i-- {
		cur = memro.Dir(
			memro.Entry(fmt.Sprintf("f_%03d.txt", i), memro.File(1, 1)),
			memro.Entry(fmt.Sprintf("sub_%03d", i), cur),
		)
	}
	ns := memro.NewNamespace()
	ns.Mount("local", cur)

	sess := memro.OpenSession(ns, memro.Options{ChunkSize: 1})
	defer sess.Close()

	pr, pw := io.Pipe()
	var errBuf bytes.Buffer

	doneCode := make(chan find.ExitCode, 1)
	go func() {
		env := find.Env{WorkingURI: mustURI(t, "z9://local/"), MaxInFlight: 4}
		code := find.Run(
			context.Background(),
			env,
			sess,
			[]string{"."},
			z9stream.NewBatchWriter(pw, nil),
			z9stream.NewBatchWriter(&errBuf, nil),
		)
		_ = pw.Close()
		doneCode <- code
	}()

	// Read just one small chunk, then close downstream pipe (simulating `| head -n 1`).
	buf := make([]byte, 128)
	if _, err := pr.Read(buf); err != nil {
		t.Fatalf("pipe read: %v", err)
	}
	_ = pr.Close()

	code := <-doneCode
	if code != find.ExitOK {
		t.Fatalf("expected clean ExitOK (0) on downstream close, got %d (stderr=%s)", code, errBuf.String())
	}
	if errBuf.Len() != 0 {
		t.Fatalf("expected zero stderr diagnostics on downstream EPIPE, got: %s", errBuf.String())
	}
	if opens := sess.Stats().OpenReadOps.Load(); opens >= 50 {
		t.Fatalf("expected traversal to stop early after downstream close, but opened %d/200 dirs", opens)
	}
}
