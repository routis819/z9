package memro

import (
	"context"
	"fmt"

	"github.com/routis819/z9/internal/z9err"
	"github.com/routis819/z9/internal/z9ro"
	"github.com/routis819/z9/internal/z9uri"
	"github.com/routis819/z9/internal/z9wire"
)

const rootFidBase z9ro.Fid = 0x80000000

func OpenSession(ns *Namespace, opts Options) *Session {
	if opts.ChunkSize <= 0 {
		opts.ChunkSize = 2
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Session{
		ns:       ns,
		opts:     opts,
		ctx:      ctx,
		cancel:   cancel,
		sqCh:     make(chan []z9ro.SQE, 64),
		cqCh:     make(chan z9ro.CQE, 256),
		fids:     make(map[z9ro.Fid]*fidState),
		nextRoot: rootFidBase,
	}
	s.wg.Add(1)
	go s.worker()
	return s
}

func (s *Session) Stats() *Stats { return &s.stats }

func (s *Session) ActiveFidCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.fids)
}

func (s *Session) AttachRoot(ctx context.Context, target z9uri.URI) (z9ro.RootBinding, error) {
	select {
	case <-ctx.Done():
		return z9ro.RootBinding{}, ctx.Err()
	case <-s.ctx.Done():
		return z9ro.RootBinding{}, z9err.New(z9err.CodeIOErr, "session closed")
	default:
	}

	m, ok := s.ns.mounts[target.Authority()]
	if !ok {
		return z9ro.RootBinding{}, z9err.New(z9err.CodeNotFound, fmt.Sprintf("unknown mount authority %q", target.Authority()))
	}

	cur, curMount := m.root, m.id
	if cur.WalkErr != nil {
		return z9ro.RootBinding{}, cur.WalkErr
	}

	for _, seg := range target.Segments() {
		if cur.Kind != z9wire.KindDir {
			return z9ro.RootBinding{}, z9err.New(z9err.CodeNotFound, "not a directory along starting-point path")
		}
		child, exists := cur.Children[seg]
		if !exists {
			return z9ro.RootBinding{}, z9err.New(z9err.CodeNotFound, fmt.Sprintf("starting-point %q not found", target.String()))
		}
		if child.WalkErr != nil {
			return z9ro.RootBinding{}, child.WalkErr
		}
		cur = child
		if cur.Mount != 0 {
			curMount = cur.Mount
		}
	}

	s.mu.Lock()
	fid := s.nextRoot
	s.nextRoot++
	s.fids[fid] = &fidState{node: cur, mount: curMount}
	s.mu.Unlock()

	return z9ro.RootBinding{URI: target, Fid: fid, Kind: cur.Kind, Mount: curMount}, nil
}

func (s *Session) Submit(ctx context.Context, batch []z9ro.SQE) error {
	if len(batch) == 0 {
		return nil
	}
	cp := make([]z9ro.SQE, len(batch))
	copy(cp, batch)
	s.stats.SubmittedSQEs.Add(int64(len(cp)))

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-s.ctx.Done():
		return z9err.New(z9err.CodeIOErr, "session closed")
	case s.sqCh <- cp:
		return nil
	}
}

func (s *Session) Wait(ctx context.Context, dst []z9ro.CQE) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}
	select {
	case <-ctx.Done():
		return 0, ctx.Err()
	case <-s.ctx.Done():
		return 0, z9err.New(z9err.CodeIOErr, "session closed")
	case first, ok := <-s.cqCh:
		if !ok {
			return 0, z9err.New(z9err.CodeIOErr, "session closed")
		}
		dst[0] = first
		n := 1
		for n < len(dst) {
			select {
			case next, ok := <-s.cqCh:
				if !ok {
					return n, nil
				}
				dst[n] = next
				n++
			default:
				return n, nil
			}
		}
		return n, nil
	}
}

func (s *Session) Close() error {
	s.closeOnce.Do(func() {
		s.cancel()
		s.wg.Wait()
	})
	return nil
}

func (s *Session) worker() {
	defer s.wg.Done()
	for {
		select {
		case <-s.ctx.Done():
			return
		case batch := <-s.sqCh:
			s.processBatch(batch)
		}
	}
}

func (s *Session) processBatch(batch []z9ro.SQE) {
	failedFid := make(map[z9ro.Fid]error)
	for _, sqe := range batch {
		if s.ctx.Err() != nil {
			return
		}
		if s.opts.OnSQE != nil {
			s.opts.OnSQE(s.ctx, sqe)
			if s.ctx.Err() != nil {
				return
			}
		}
		cqe := s.execOne(sqe, failedFid)
		select {
		case <-s.ctx.Done():
			return
		case s.cqCh <- cqe:
		}
	}
}
