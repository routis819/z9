// Package z9ro defines the 5-verb read-only asynchronous SQ/CQ batch session
// boundary used by z9 discovery utilities.
package z9ro

import (
	"context"

	"github.com/routis819/z9/internal/z9uri"
	"github.com/routis819/z9/internal/z9wire"
)

type (
	Fid     uint32
	Tag     uint64
	MountID uint64 // Opaque mount/provider boundary token for -one-fs (not POSIX dev_t)
	Opcode  uint8
)

const (
	OpWalk     Opcode = iota + 1 // Walk(Fid -> NewFid, Name)
	OpOpenRead                   // OpenRead(Fid) for directory enumeration
	OpReadDir                    // ReadDir(Fid) -> yields chunked DirEnt slice + More flag
	OpStat                       // Stat(Fid) -> populates Meta
	OpClunk                      // Clunk(Fid) -> releases Fid in caller's table
)

type SQE struct {
	Tag    Tag
	Op     Opcode
	Fid    Fid
	NewFid Fid    // Client-allocated unused Fid for OpWalk
	Name   string // Decoded child segment for OpWalk ("" clones Fid -> NewFid)
}

type DirEnt struct {
	Name string
	Kind z9wire.ResKind
}

type CQE struct {
	Tag     Tag
	Err     error
	Kind    z9wire.ResKind
	Mount   MountID
	Entries []DirEnt
	More    bool
	Meta    z9wire.Meta
}

// RootBinding binds a resolved canonical starting-point URI to an initial Fid.
type RootBinding struct {
	URI   z9uri.URI
	Fid   Fid
	Kind  z9wire.ResKind
	Mount MountID
}

// Session abstracts asynchronous batched namespace traversal across mock,
// in-process host adapters (hostro), and out-of-process z9d transports.
type Session interface {
	AttachRoot(ctx context.Context, target z9uri.URI) (RootBinding, error)
	Submit(ctx context.Context, batch []SQE) error
	Wait(ctx context.Context, dst []CQE) (int, error)
	Close() error
}
