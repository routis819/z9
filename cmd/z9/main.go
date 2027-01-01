// Command z9 dispatches z9 userland tools (e.g. `./bin/z9 find`, `./bin/z9 z9fmt`)
// during hosted Linux development without colliding with host $PATH binaries.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/routis819/z9/internal/find"
	"github.com/routis819/z9/internal/hostboot"
	"github.com/routis819/z9/internal/z9err"
	"github.com/routis819/z9/internal/z9fmt"
	"github.com/routis819/z9/internal/z9wire"
)

func main() {
	hostboot.InitProcess()
	stderr := hostboot.Stderr()

	if len(os.Args) < 2 {
		emitUsageErr(stderr, "usage: z9 <subcommand> [args...] (available: find, z9fmt)")
		os.Exit(2)
	}

	sub := os.Args[1]
	subArgs := os.Args[2:]

	switch sub {
	case "find":
		env, err := hostboot.DefaultFindEnv()
		if err != nil {
			emitUsageErr(stderr, err.Error())
			os.Exit(int(find.ExitUsageError))
		}
		sess := hostboot.OpenBootstrapSession()
		defer sess.Close()
		code := find.Run(context.Background(), env, sess, subArgs, hostboot.Stdout(), stderr)
		os.Exit(int(code))

	case "z9fmt":
		code := z9fmt.Run(subArgs, hostboot.Stdin(), hostboot.Stdout(), stderr)
		os.Exit(int(code))

	default:
		emitUsageErr(stderr, fmt.Sprintf("unknown z9 subcommand %q (available: find, z9fmt)", sub))
		os.Exit(2)
	}
}

func emitUsageErr(stderr interface {
	WriteLine([]byte) error
	Flush() error
}, msg string) {
	var buf [256]byte
	_ = stderr.WriteLine(z9wire.AppendDiag(buf[:0], z9wire.Diag{
		Sev:  z9wire.SevErr,
		Code: z9err.CodeInvalidArg,
		Msg:  msg,
	}))
	_ = stderr.Flush()
}
