package memro

import (
	"fmt"

	"github.com/routis819/z9/internal/z9err"
	"github.com/routis819/z9/internal/z9ro"
	"github.com/routis819/z9/internal/z9wire"
)

func failFidCQE(tag z9ro.Tag, failedFid map[z9ro.Fid]error, fid z9ro.Fid, err error) z9ro.CQE {
	failedFid[fid] = err
	return z9ro.CQE{Tag: tag, Err: err}
}

func (s *Session) execOne(sqe z9ro.SQE, failedFid map[z9ro.Fid]error) z9ro.CQE {
	s.mu.Lock()
	defer s.mu.Unlock()

	if prevErr, bad := failedFid[sqe.Fid]; bad && sqe.Op != z9ro.OpClunk {
		return z9ro.CQE{Tag: sqe.Tag, Err: prevErr}
	}

	switch sqe.Op {
	case z9ro.OpWalk:
		return s.execWalk(sqe, failedFid)
	case z9ro.OpOpenRead:
		return s.execOpenRead(sqe, failedFid)
	case z9ro.OpReadDir:
		return s.execReadDir(sqe)
	case z9ro.OpStat:
		return s.execStat(sqe)
	case z9ro.OpClunk:
		s.stats.ClunkOps.Add(1)
		delete(s.fids, sqe.Fid)
		return z9ro.CQE{Tag: sqe.Tag}
	default:
		return z9ro.CQE{Tag: sqe.Tag, Err: z9err.New(z9err.CodeInvalidArg, "unknown z9ro opcode")}
	}
}

func (s *Session) execWalk(sqe z9ro.SQE, failedFid map[z9ro.Fid]error) z9ro.CQE {
	s.stats.WalkOps.Add(1)
	parent, ok := s.fids[sqe.Fid]
	if !ok {
		return failFidCQE(sqe.Tag, failedFid, sqe.NewFid, z9err.New(z9err.CodeInvalidArg, "walk: unknown parent fid"))
	}
	if _, inUse := s.fids[sqe.NewFid]; inUse {
		return failFidCQE(sqe.Tag, failedFid, sqe.NewFid, z9err.New(z9err.CodeInvalidArg, "walk: new_fid already in use"))
	}
	if sqe.Name == "" {
		s.fids[sqe.NewFid] = &fidState{node: parent.node, mount: parent.mount}
		return z9ro.CQE{Tag: sqe.Tag, Kind: parent.node.Kind, Mount: parent.mount}
	}
	if parent.node.Kind != z9wire.KindDir {
		return failFidCQE(sqe.Tag, failedFid, sqe.NewFid, z9err.New(z9err.CodeInvalidArg, "walk: parent fid is not a directory"))
	}
	child, exists := parent.node.Children[sqe.Name]
	if !exists {
		return failFidCQE(sqe.Tag, failedFid, sqe.NewFid, z9err.New(z9err.CodeNotFound, fmt.Sprintf("entry %q not found", sqe.Name)))
	}
	if child.WalkErr != nil {
		return failFidCQE(sqe.Tag, failedFid, sqe.NewFid, child.WalkErr)
	}
	mnt := parent.mount
	if child.Mount != 0 {
		mnt = child.Mount
	}
	s.fids[sqe.NewFid] = &fidState{node: child, mount: mnt}
	return z9ro.CQE{Tag: sqe.Tag, Kind: child.Kind, Mount: mnt}
}

func (s *Session) execOpenRead(sqe z9ro.SQE, failedFid map[z9ro.Fid]error) z9ro.CQE {
	s.stats.OpenReadOps.Add(1)
	st, ok := s.fids[sqe.Fid]
	if !ok {
		return z9ro.CQE{Tag: sqe.Tag, Err: z9err.New(z9err.CodeInvalidArg, "open: unknown fid")}
	}
	if st.node.Kind != z9wire.KindDir {
		return failFidCQE(sqe.Tag, failedFid, sqe.Fid, z9err.New(z9err.CodeInvalidArg, "open: fid is not a directory"))
	}
	if st.node.OpenErr != nil {
		return failFidCQE(sqe.Tag, failedFid, sqe.Fid, st.node.OpenErr)
	}
	st.opened, st.offset = true, 0
	return z9ro.CQE{Tag: sqe.Tag, Kind: st.node.Kind, Mount: st.mount}
}

func (s *Session) execReadDir(sqe z9ro.SQE) z9ro.CQE {
	s.stats.ReadDirChunks.Add(1)
	st, ok := s.fids[sqe.Fid]
	if !ok {
		return z9ro.CQE{Tag: sqe.Tag, Err: z9err.New(z9err.CodeInvalidArg, "readdir: unknown fid")}
	}
	if !st.opened {
		return z9ro.CQE{Tag: sqe.Tag, Err: z9err.New(z9err.CodeInvalidArg, "readdir: fid not opened")}
	}
	total := len(st.node.Order)
	if st.offset >= total {
		return z9ro.CQE{Tag: sqe.Tag, More: false}
	}
	end := min(st.offset+s.opts.ChunkSize, total)
	entries := make([]z9ro.DirEnt, 0, end-st.offset)
	for _, name := range st.node.Order[st.offset:end] {
		entries = append(entries, z9ro.DirEnt{Name: name, Kind: st.node.Children[name].Kind})
	}
	st.offset = end
	return z9ro.CQE{Tag: sqe.Tag, Entries: entries, More: st.offset < total}
}

func (s *Session) execStat(sqe z9ro.SQE) z9ro.CQE {
	s.stats.StatOps.Add(1)
	st, ok := s.fids[sqe.Fid]
	if !ok {
		return z9ro.CQE{Tag: sqe.Tag, Err: z9err.New(z9err.CodeInvalidArg, "stat: unknown fid")}
	}
	if st.node.StatErr != nil {
		return z9ro.CQE{Tag: sqe.Tag, Err: st.node.StatErr}
	}
	return z9ro.CQE{
		Tag:  sqe.Tag,
		Kind: st.node.Kind,
		Meta: z9wire.Meta{HasSize: true, Size: st.node.Size, HasMtime: true, MtimeNS: st.node.MtimeNS},
	}
}
