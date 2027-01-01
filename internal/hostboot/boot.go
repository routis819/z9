// Package hostboot confines host OS bootstrap wiring (SIGPIPE handling, EPIPE
// classification, wall-clock injection, and stdio binding) outside userland packages.
package hostboot

import (
	"errors"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/routis819/z9/internal/find"
	"github.com/routis819/z9/internal/z9ro"
	"github.com/routis819/z9/internal/z9ro/memro"
	"github.com/routis819/z9/internal/z9stream"
	"github.com/routis819/z9/internal/z9uri"
)

const defaultBootstrapWorkingURI = "z9://local/work"

// InitProcess suppresses default SIGPIPE termination so closed downstream pipes
// surface as clean write errors translated to z9stream.ErrDownstreamClosed.
func InitProcess() {
	signal.Ignore(syscall.SIGPIPE)
}

func IsBrokenPipe(err error) bool {
	return errors.Is(err, syscall.EPIPE)
}

func Stdin() io.Reader {
	return os.Stdin
}

func Stdout() *z9stream.BatchWriter {
	return z9stream.NewBatchWriter(os.Stdout, IsBrokenPipe)
}

func Stderr() *z9stream.BatchWriter {
	return z9stream.NewBatchWriter(os.Stderr, IsBrokenPipe)
}

// DefaultFindEnv builds an explicit find.Env from Z9_WORKING_URI (or default demo root)
// and a single UTC nanosecond clock sample.
func DefaultFindEnv() (find.Env, error) {
	rawURI := os.Getenv("Z9_WORKING_URI")
	if rawURI == "" {
		rawURI = defaultBootstrapWorkingURI
	}
	u, err := z9uri.Parse(rawURI)
	if err != nil {
		return find.Env{}, err
	}
	return find.Env{
		WorkingURI: u,
		NowUTCNS:   time.Now().UTC().UnixNano(),
	}, nil
}

// OpenBootstrapSession returns the Stage 1 asynchronous demo session.
// Stage 2 swaps this binding to internal/hostro, and Stage 3 to z9d client IPC.
func OpenBootstrapSession() z9ro.Session {
	return memro.OpenSession(memro.DefaultDemoNamespace(), memro.Options{})
}
