package find

import (
	"context"

	"github.com/routis819/z9/internal/z9err"
	"github.com/routis819/z9/internal/z9ro"
	"github.com/routis819/z9/internal/z9stream"
	"github.com/routis819/z9/internal/z9uri"
	"github.com/routis819/z9/internal/z9wire"
)

// Run executes a pure read-only traversal without reading stdin, streaming canonical
// (res ...) records to stdout and (diag ...) records to stderr.
func Run(
	ctx context.Context,
	env Env,
	sess z9ro.Session,
	argv []string,
	stdout z9stream.FlushWriter,
	stderr z9stream.FlushWriter,
) ExitCode {
	spec, roots, err := ParseArgs(env, argv)
	if err != nil {
		writeDiag(stderr, z9wire.Diag{
			Sev:  z9wire.SevErr,
			Code: z9err.CodeOf(err),
			Msg:  err.Error(),
		})
		_ = stderr.Flush()
		return ExitUsageError
	}

	maxInFlight := env.MaxInFlight
	if maxInFlight <= 0 {
		maxInFlight = defaultMaxInFlight
	}
	if maxInFlight < 2 {
		maxInFlight = 2
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	w := newWalker(runCtx, cancel, sess, spec, maxInFlight, stdout, stderr)
	code := w.execute(roots)
	_ = stdout.Flush()
	_ = stderr.Flush()
	return code
}

func (w *walker) execute(roots []z9uri.URI) ExitCode {
	emptyWindow := w.spec.MaxDepth >= 0 && w.spec.MaxDepth < w.spec.MinDepth

	for _, rootURI := range roots {
		if w.downstreamClosed || w.ctx.Err() != nil {
			break
		}
		rb, err := w.sess.AttachRoot(w.ctx, rootURI)
		if err != nil {
			code := z9err.CodeOf(err)
			w.emitDiagErr(code, rootURI.String(), z9wire.KindUnknown, err.Error())
			if code == z9err.CodeBoundaryViolation || code == z9err.CodeInvalidArg {
				return ExitUsageError
			}
			continue
		}
		if emptyWindow {
			w.queueClunk(rb.Fid)
			continue
		}
		w.scheduleRoot(rb)
	}

	cqeBuf := make([]z9ro.CQE, 64)

	for !w.downstreamClosed {
		w.pumpPendingTasks()
		if len(w.outBatch) > 0 {
			batch := w.outBatch
			w.outBatch = nil
			if err := w.sess.Submit(w.ctx, batch); err != nil {
				if w.ctx.Err() == nil {
					w.emitDiagErr(z9err.CodeOf(err), "", z9wire.KindUnknown, err.Error())
				}
				break
			}
		}
		if err := w.stdout.Flush(); err != nil {
			w.handleStdoutErr(err)
			break
		}
		if len(w.inflight) == 0 && len(w.workLIFO) == 0 {
			break
		}

		n, err := w.sess.Wait(w.ctx, cqeBuf)
		if err != nil {
			if w.ctx.Err() == nil && !w.downstreamClosed {
				w.emitDiagErr(z9err.CodeOf(err), "", z9wire.KindUnknown, err.Error())
			}
			break
		}
		for i := 0; i < n && !w.downstreamClosed; i++ {
			w.handleCQE(cqeBuf[i])
		}
	}

	if w.downstreamClosed {
		w.cancel()
		_ = w.sess.Close()
	}

	if w.hadPartialErr {
		return ExitPartialError
	}
	return ExitOK
}

func (w *walker) handleCQE(cqe z9ro.CQE) {
	op, ok := w.inflight[cqe.Tag]
	if !ok {
		return
	}
	delete(w.inflight, cqe.Tag)

	switch op.purpose {
	case purposeClunk:
		return

	case purposeLeafWalk:
		lt := op.leaf
		if cqe.Err != nil {
			lt.walkFailed = true
			w.emitDiagErr(z9err.CodeOf(cqe.Err), lt.uri.String(), lt.kind, cqe.Err.Error())
			return
		}
		if cqe.Kind != "" {
			lt.kind = cqe.Kind
		}

	case purposeLeafStat:
		lt := op.leaf
		if lt.walkFailed {
			if lt.parent != nil {
				w.childCompleted(lt.parent)
			}
			return
		}
		if cqe.Err != nil {
			w.emitDiagErr(z9err.CodeOf(cqe.Err), lt.uri.String(), lt.kind, cqe.Err.Error())
			if lt.parent != nil {
				w.childCompleted(lt.parent)
			}
			return
		}
		if cqe.Kind != "" {
			lt.kind = cqe.Kind
		}
		if lt.depth >= 1 && w.spec.Prune != nil {
			cand := Candidate{URI: lt.uri.String(), Name: lt.name, Kind: lt.kind, Depth: lt.depth, Meta: cqe.Meta}
			if w.spec.Prune.Eval(cand, w.spec.AnchorTimeNS) {
				if lt.parent != nil {
					w.childCompleted(lt.parent)
				}
				return
			}
		}
		w.considerEmit(lt.uri, lt.name, lt.kind, lt.depth, cqe.Meta)
		if lt.parent != nil {
			w.childCompleted(lt.parent)
		}

	case purposeDirWalk:
		df := op.frame
		if cqe.Err != nil {
			df.openFailed = true
			df.readDone = true
			df.statDone = true
			df.hasFid = false
			w.releaseClientFid(df.fid)
			w.emitDiagErr(z9err.CodeOf(cqe.Err), df.uri.String(), z9wire.KindDir, cqe.Err.Error())
			if !op.pipelined && !w.requireStat {
				w.maybeFinishDirFrame(df)
			}
			return
		}
		df.mount = cqe.Mount
		if !w.requireStat {
			w.afterDirWalkAndStat(df, op.pipelined)
		}

	case purposeDirStat:
		df := op.frame
		if df.openFailed && !df.hasFid {
			if !op.pipelined {
				w.maybeFinishDirFrame(df)
			}
			return
		}
		if cqe.Err != nil {
			df.statDone = true
			w.emitDiagErr(z9err.CodeOf(cqe.Err), df.uri.String(), z9wire.KindDir, cqe.Err.Error())
			if !op.pipelined {
				df.readDone = true
			}
			w.maybeFinishDirFrame(df)
			return
		}
		df.meta = cqe.Meta
		df.statDone = true
		w.afterDirWalkAndStat(df, op.pipelined)

	case purposeDirOpen:
		df := op.frame
		if cqe.Err != nil {
			if df.hasFid {
				w.emitDiagErr(z9err.CodeOf(cqe.Err), df.uri.String(), z9wire.KindDir, cqe.Err.Error())
			}
			df.openFailed = true
			df.readDone = true
		}

	case purposeDirRead:
		df := op.frame
		if df.openFailed {
			df.readDone = true
			w.maybeFinishDirFrame(df)
			return
		}
		if cqe.Err != nil {
			w.emitDiagErr(z9err.CodeOf(cqe.Err), df.uri.String(), z9wire.KindDir, cqe.Err.Error())
			df.readDone = true
			w.maybeFinishDirFrame(df)
			return
		}

		var batchTasks []pendingTask
		for _, ent := range cqe.Entries {
			if w.downstreamClosed {
				return
			}
			if task, queued := w.classifyDirEntry(df, ent); queued {
				batchTasks = append(batchTasks, task)
			}
		}
		// Push in reverse order so LIFO pops entries in natural directory order.
		for i := len(batchTasks) - 1; i >= 0; i-- {
			w.workLIFO = append(w.workLIFO, batchTasks[i])
		}

		if cqe.More && !w.downstreamClosed {
			tRead := w.allocTag(inflightOp{purpose: purposeDirRead, frame: df})
			w.outBatch = append(w.outBatch, z9ro.SQE{Tag: tRead, Op: z9ro.OpReadDir, Fid: df.fid})
			return
		}

		df.readDone = true
		// Pump child tasks immediately while parent Fid is still open, then release parent Fid if unwalkedKids == 0.
		w.pumpPendingTasks()
		w.maybeFinishDirFrame(df)
	}
}
