package main

import (
	"context"
	"os"

	"github.com/routis819/z9/internal/find"
	"github.com/routis819/z9/internal/hostboot"
	"github.com/routis819/z9/internal/z9err"
	"github.com/routis819/z9/internal/z9wire"
)

func main() {
	hostboot.InitProcess()
	stdout := hostboot.Stdout()
	stderr := hostboot.Stderr()

	env, err := hostboot.DefaultFindEnv()
	if err != nil {
		var buf [256]byte
		_ = stderr.WriteLine(z9wire.AppendDiag(buf[:0], z9wire.Diag{
			Sev:  z9wire.SevErr,
			Code: z9err.CodeOf(err),
			Msg:  err.Error(),
		}))
		_ = stderr.Flush()
		os.Exit(int(find.ExitUsageError))
	}

	sess := hostboot.OpenBootstrapSession()
	defer sess.Close()

	code := find.Run(context.Background(), env, sess, os.Args[1:], stdout, stderr)
	os.Exit(int(code))
}
