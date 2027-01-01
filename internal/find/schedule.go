package find

import (
	"github.com/routis819/z9/internal/z9err"
	"github.com/routis819/z9/internal/z9ro"
	"github.com/routis819/z9/internal/z9wire"
)

func (w *walker) scheduleRoot(rb z9ro.RootBinding) {
	name := rb.URI.BaseName()
	canDescend := rb.Kind == z9wire.KindDir && (w.spec.MaxDepth < 0 || 0 < w.spec.MaxDepth)

	if rb.Kind != z9wire.KindDir {
		if !w.requireStat {
			w.considerEmit(rb.URI, name, rb.Kind, 0, z9wire.Meta{})
			w.queueClunk(rb.Fid)
			return
		}
		lt := &leafTask{
			uri:       rb.URI,
			name:      name,
			kind:      rb.Kind,
			depth:     0,
			rootMount: rb.Mount,
			fid:       rb.Fid,
		}
		statTag := w.allocTag(inflightOp{purpose: purposeLeafStat, leaf: lt})
		w.outBatch = append(w.outBatch, z9ro.SQE{Tag: statTag, Op: z9ro.OpStat, Fid: rb.Fid})
		w.queueClunk(rb.Fid)
		return
	}

	df := &dirFrame{
		uri:       rb.URI,
		name:      name,
		depth:     0,
		rootMount: rb.Mount,
		mount:     rb.Mount,
		fid:       rb.Fid,
		hasFid:    true,
		statDone:  !w.requireStat,
		readDone:  !canDescend,
	}

	if w.requireStat {
		tStat := w.allocTag(inflightOp{purpose: purposeDirStat, frame: df, pipelined: canDescend})
		w.outBatch = append(w.outBatch, z9ro.SQE{Tag: tStat, Op: z9ro.OpStat, Fid: rb.Fid})
	} else {
		w.onDirMetaReady(df)
	}

	if canDescend {
		tOpen := w.allocTag(inflightOp{purpose: purposeDirOpen, frame: df})
		tRead := w.allocTag(inflightOp{purpose: purposeDirRead, frame: df})
		w.outBatch = append(w.outBatch,
			z9ro.SQE{Tag: tOpen, Op: z9ro.OpOpenRead, Fid: rb.Fid},
			z9ro.SQE{Tag: tRead, Op: z9ro.OpReadDir, Fid: rb.Fid},
		)
	} else if !w.requireStat {
		w.maybeFinishDirFrame(df)
	}
}

func (w *walker) pumpPendingTasks() {
	for len(w.workLIFO) > 0 && !w.downstreamClosed {
		fid, ok := w.tryAllocFid()
		if !ok {
			return
		}
		last := len(w.workLIFO) - 1
		task := w.workLIFO[last]
		w.workLIFO = w.workLIFO[:last]
		w.submitChildTask(fid, task)
	}
}

func (w *walker) submitChildTask(newFid z9ro.Fid, task pendingTask) {
	parent := task.parent
	parentFid := parent.fid
	parent.unwalkedKids--

	if task.entKind != z9wire.KindDir {
		lt := &leafTask{
			parent:    parent,
			uri:       task.uri,
			name:      task.name,
			kind:      task.entKind,
			depth:     task.depth,
			rootMount: task.rootMount,
			fid:       newFid,
		}
		tWalk := w.allocTag(inflightOp{purpose: purposeLeafWalk, leaf: lt})
		tStat := w.allocTag(inflightOp{purpose: purposeLeafStat, leaf: lt})
		w.outBatch = append(w.outBatch,
			z9ro.SQE{Tag: tWalk, Op: z9ro.OpWalk, Fid: parentFid, NewFid: newFid, Name: task.name},
			z9ro.SQE{Tag: tStat, Op: z9ro.OpStat, Fid: newFid},
		)
		w.queueClunk(newFid)
		w.maybeReleaseDirFid(parent)
		return
	}

	canDescendByDepth := w.spec.MaxDepth < 0 || task.depth < w.spec.MaxDepth
	needPreDescentCheck := w.spec.OneFS || (w.spec.Prune != nil && w.spec.Prune.NeedsStat())
	pipelineOpen := canDescendByDepth && !needPreDescentCheck

	df := &dirFrame{
		uri:       task.uri,
		name:      task.name,
		depth:     task.depth,
		rootMount: task.rootMount,
		fid:       newFid,
		hasFid:    true,
		statDone:  !w.requireStat,
		readDone:  !pipelineOpen,
		parent:    parent,
	}

	tWalk := w.allocTag(inflightOp{purpose: purposeDirWalk, frame: df, pipelined: pipelineOpen})
	w.outBatch = append(w.outBatch, z9ro.SQE{
		Tag:    tWalk,
		Op:     z9ro.OpWalk,
		Fid:    parentFid,
		NewFid: newFid,
		Name:   task.name,
	})
	if w.requireStat {
		tStat := w.allocTag(inflightOp{purpose: purposeDirStat, frame: df, pipelined: pipelineOpen})
		w.outBatch = append(w.outBatch, z9ro.SQE{Tag: tStat, Op: z9ro.OpStat, Fid: newFid})
	}
	if pipelineOpen {
		tOpen := w.allocTag(inflightOp{purpose: purposeDirOpen, frame: df})
		tRead := w.allocTag(inflightOp{purpose: purposeDirRead, frame: df})
		w.outBatch = append(w.outBatch,
			z9ro.SQE{Tag: tOpen, Op: z9ro.OpOpenRead, Fid: newFid},
			z9ro.SQE{Tag: tRead, Op: z9ro.OpReadDir, Fid: newFid},
		)
	}
	w.maybeReleaseDirFid(parent)
}

func (w *walker) afterDirWalkAndStat(df *dirFrame, pipelined bool) {
	if df.depth >= 1 && w.spec.Prune != nil && w.spec.Prune.NeedsStat() {
		cand := Candidate{URI: df.uri.String(), Name: df.name, Kind: z9wire.KindDir, Depth: df.depth, Meta: df.meta}
		if w.spec.Prune.Eval(cand, w.spec.AnchorTimeNS) {
			df.readDone = true
			w.maybeFinishDirFrame(df)
			return
		}
	}

	w.onDirMetaReady(df)
	if w.downstreamClosed {
		return
	}

	if !pipelined {
		canDescend := (w.spec.MaxDepth < 0 || df.depth < w.spec.MaxDepth) &&
			(!w.spec.OneFS || df.mount == df.rootMount)
		if canDescend {
			df.readDone = false
			tOpen := w.allocTag(inflightOp{purpose: purposeDirOpen, frame: df})
			tRead := w.allocTag(inflightOp{purpose: purposeDirRead, frame: df})
			w.outBatch = append(w.outBatch,
				z9ro.SQE{Tag: tOpen, Op: z9ro.OpOpenRead, Fid: df.fid},
				z9ro.SQE{Tag: tRead, Op: z9ro.OpReadDir, Fid: df.fid},
			)
			return
		}
	}

	w.maybeFinishDirFrame(df)
}

func (w *walker) onDirMetaReady(df *dirFrame) {
	if df.depth < w.spec.MinDepth || !w.spec.AllowsKind(z9wire.KindDir) {
		return
	}
	cand := Candidate{
		URI:   df.uri.String(),
		Name:  df.name,
		Kind:  z9wire.KindDir,
		Depth: df.depth,
		Meta:  df.meta,
	}
	if !w.spec.Match.Eval(cand, w.spec.AnchorTimeNS) {
		return
	}
	rec := w.buildRes(cand.URI, df.name, z9wire.KindDir, df.depth, df.meta)
	if w.spec.Order == OrderPost {
		df.holdPostRes = true
		df.postRes = rec
		return
	}
	w.writeRes(rec)
}

func (w *walker) classifyDirEntry(parent *dirFrame, ent z9ro.DirEnt) (pendingTask, bool) {
	childURI, err := parent.uri.Child(ent.Name)
	if err != nil {
		w.emitDiagErr(z9err.CodeOf(err), parent.uri.String(), z9wire.KindDir, err.Error())
		return pendingTask{}, false
	}
	childDepth := parent.depth + 1
	childURIStr := childURI.String()

	if ent.Kind != z9wire.KindUnknown && w.spec.Prune != nil && !w.spec.Prune.NeedsStat() {
		cand := Candidate{URI: childURIStr, Name: ent.Name, Kind: ent.Kind, Depth: childDepth}
		if w.spec.Prune.Eval(cand, w.spec.AnchorTimeNS) {
			return pendingTask{}, false
		}
	}

	if ent.Kind != z9wire.KindDir && ent.Kind != z9wire.KindUnknown && !w.requireStat {
		w.considerEmit(childURI, ent.Name, ent.Kind, childDepth, z9wire.Meta{})
		return pendingTask{}, false
	}

	if ent.Kind == z9wire.KindDir && w.spec.MaxDepth >= 0 && childDepth >= w.spec.MaxDepth && !w.requireStat {
		w.considerEmit(childURI, ent.Name, z9wire.KindDir, childDepth, z9wire.Meta{})
		return pendingTask{}, false
	}

	parent.pendingKids++
	parent.unwalkedKids++
	return pendingTask{
		parent:    parent,
		uri:       childURI,
		name:      ent.Name,
		entKind:   ent.Kind,
		depth:     childDepth,
		rootMount: parent.rootMount,
	}, true
}
