package find

import (
	"context"
	"errors"

	"github.com/routis819/z9/internal/z9err"
	"github.com/routis819/z9/internal/z9ro"
	"github.com/routis819/z9/internal/z9stream"
	"github.com/routis819/z9/internal/z9uri"
	"github.com/routis819/z9/internal/z9wire"
)

const (
	defaultMaxInFlight = 64
	rootFidThreshold   = 0x80000000
)

// dirFrame tracks directory Fid lifetime separately from post-order subtree completion.
type dirFrame struct {
	uri       z9uri.URI
	name      string
	depth     int64
	rootMount z9ro.MountID
	mount     z9ro.MountID
	fid       z9ro.Fid
	hasFid    bool

	statDone   bool
	meta       z9wire.Meta
	openFailed bool
	readDone   bool

	// unwalkedKids counts direct children in workLIFO that still need this dir's fid for OpWalk.
	// Once statDone && readDone && unwalkedKids == 0, fid is clunked immediately.
	unwalkedKids int

	// Post-order emission barrier:
	parent      *dirFrame
	pendingKids int
	holdPostRes bool
	postRes     z9wire.Res
}

type pendingTask struct {
	parent    *dirFrame
	uri       z9uri.URI
	name      string
	entKind   z9wire.ResKind
	depth     int64
	rootMount z9ro.MountID
}

type tagPurpose uint8

const (
	purposeDirWalk tagPurpose = iota + 1
	purposeDirStat
	purposeDirOpen
	purposeDirRead
	purposeLeafWalk
	purposeLeafStat
	purposeClunk
)

type inflightOp struct {
	purpose   tagPurpose
	frame     *dirFrame
	leaf      *leafTask
	pipelined bool
}

type leafTask struct {
	parent     *dirFrame
	uri        z9uri.URI
	name       string
	kind       z9wire.ResKind
	depth      int64
	rootMount  z9ro.MountID
	fid        z9ro.Fid
	walkFailed bool
}

type walker struct {
	ctx         context.Context
	cancel      context.CancelFunc
	sess        z9ro.Session
	spec        Spec
	requireStat bool
	maxPoolFid  z9ro.Fid

	stdout z9stream.FlushWriter
	stderr z9stream.FlushWriter

	freeFids        []z9ro.Fid
	nextOverflowFid z9ro.Fid
	nextTag         z9ro.Tag
	inflight        map[z9ro.Tag]inflightOp
	workLIFO        []pendingTask
	outBatch        []z9ro.SQE

	hadPartialErr    bool
	downstreamClosed bool
}

func newWalker(
	ctx context.Context,
	cancel context.CancelFunc,
	sess z9ro.Session,
	spec Spec,
	maxInFlight int,
	stdout z9stream.FlushWriter,
	stderr z9stream.FlushWriter,
) *walker {
	fids := make([]z9ro.Fid, maxInFlight)
	for i := 0; i < maxInFlight; i++ {
		fids[i] = z9ro.Fid(maxInFlight - i)
	}
	return &walker{
		ctx:             ctx,
		cancel:          cancel,
		sess:            sess,
		spec:            spec,
		requireStat:     spec.RequireStat(),
		maxPoolFid:      z9ro.Fid(maxInFlight),
		stdout:          stdout,
		stderr:          stderr,
		freeFids:        fids,
		nextOverflowFid: z9ro.Fid(maxInFlight + 1),
		nextTag:         1,
		inflight:        make(map[z9ro.Tag]inflightOp, maxInFlight*2),
	}
}

func (w *walker) allocTag(op inflightOp) z9ro.Tag {
	t := w.nextTag
	w.nextTag++
	w.inflight[t] = op
	return t
}

func (w *walker) tryAllocFid() (z9ro.Fid, bool) {
	if n := len(w.freeFids); n > 0 {
		fid := w.freeFids[n-1]
		w.freeFids = w.freeFids[:n-1]
		return fid, true
	}
	// Deadlock guard: mint a temporary Fid when all pooled Fids are pinned by ancestors.
	if len(w.inflight) == 0 && len(w.workLIFO) > 0 && w.nextOverflowFid < rootFidThreshold {
		fid := w.nextOverflowFid
		w.nextOverflowFid++
		return fid, true
	}
	return 0, false
}

func (w *walker) releaseClientFid(fid z9ro.Fid) {
	if fid != 0 && fid <= w.maxPoolFid {
		w.freeFids = append(w.freeFids, fid)
	}
}

func (w *walker) queueClunk(fid z9ro.Fid) {
	if fid == 0 {
		return
	}
	tag := w.allocTag(inflightOp{purpose: purposeClunk})
	w.outBatch = append(w.outBatch, z9ro.SQE{Tag: tag, Op: z9ro.OpClunk, Fid: fid})
	w.releaseClientFid(fid)
}

func (w *walker) maybeReleaseDirFid(df *dirFrame) {
	if df.hasFid && df.statDone && df.readDone && df.unwalkedKids == 0 {
		df.hasFid = false
		w.queueClunk(df.fid)
	}
}

func (w *walker) maybeFinishDirFrame(df *dirFrame) {
	w.maybeReleaseDirFid(df)
	if df.statDone && df.readDone && df.pendingKids == 0 {
		if df.holdPostRes && !w.downstreamClosed {
			df.holdPostRes = false
			w.writeRes(df.postRes)
		}
		if df.parent != nil {
			w.childCompleted(df.parent)
		}
	}
}

func (w *walker) childCompleted(parent *dirFrame) {
	parent.pendingKids--
	w.maybeFinishDirFrame(parent)
}

func (w *walker) considerEmit(uri z9uri.URI, name string, kind z9wire.ResKind, depth int64, meta z9wire.Meta) {
	if depth < w.spec.MinDepth || !w.spec.AllowsKind(kind) {
		return
	}
	uriStr := uri.String()
	cand := Candidate{URI: uriStr, Name: name, Kind: kind, Depth: depth, Meta: meta}
	if !w.spec.Match.Eval(cand, w.spec.AnchorTimeNS) {
		return
	}
	w.writeRes(w.buildRes(uriStr, name, kind, depth, meta))
}

func (w *walker) buildRes(uriStr, name string, kind z9wire.ResKind, depth int64, meta z9wire.Meta) z9wire.Res {
	var outMeta z9wire.Meta
	if w.requireStat {
		outMeta = meta
	}
	return z9wire.Res{
		Ref:      z9wire.Ref{URI: uriStr, Kind: kind},
		Name:     name,
		HasDepth: true,
		Depth:    depth,
		Meta:     outMeta,
	}
}

func (w *walker) writeRes(r z9wire.Res) {
	if w.downstreamClosed {
		return
	}
	var buf [256]byte
	if err := w.stdout.WriteLine(z9wire.AppendRes(buf[:0], r)); err != nil {
		w.handleStdoutErr(err)
	}
}

func (w *walker) handleStdoutErr(err error) {
	if errors.Is(err, z9stream.ErrDownstreamClosed) {
		w.downstreamClosed = true
		return
	}
	w.downstreamClosed = true
	w.emitDiagErr(z9err.CodeIOErr, "", z9wire.KindUnknown, err.Error())
}

func (w *walker) emitDiagErr(code z9err.Code, uriStr string, kind z9wire.ResKind, msg string) {
	w.hadPartialErr = true
	d := z9wire.Diag{Sev: z9wire.SevErr, Code: code, Msg: msg}
	if uriStr != "" {
		if kind == "" {
			kind = z9wire.KindUnknown
		}
		d.HasRef = true
		d.Ref = z9wire.Ref{URI: uriStr, Kind: kind}
	}
	writeDiag(w.stderr, d)
	_ = w.stderr.Flush()
}

func writeDiag(w z9stream.FlushWriter, d z9wire.Diag) {
	var buf [256]byte
	_ = w.WriteLine(z9wire.AppendDiag(buf[:0], d))
}
