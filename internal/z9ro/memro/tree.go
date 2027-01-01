// Package memro provides an asynchronous, chunked, error-injecting in-memory
// implementation of z9ro.Session for verifying streaming pipelines and backpressure.
package memro

import (
	"context"
	"sync"
	"sync/atomic"

	"github.com/routis819/z9/internal/z9err"
	"github.com/routis819/z9/internal/z9ro"
	"github.com/routis819/z9/internal/z9wire"
)

// Node describes an immutable in-memory resource node in a logical mount tree.
type Node struct {
	Kind     z9wire.ResKind
	Mount    z9ro.MountID // 0 inherits parent mount ID
	Size     int64
	MtimeNS  int64
	WalkErr  error // Injected error on OpWalk / AttachRoot into this node
	OpenErr  error // Injected error on OpOpenRead
	StatErr  error // Injected error on OpStat
	Order    []string
	Children map[string]*Node
}

// Dir constructs a directory node with deterministic child iteration order.
func Dir(entries ...NamedNode) *Node {
	n := &Node{
		Kind:     z9wire.KindDir,
		Children: make(map[string]*Node, len(entries)),
		Order:    make([]string, 0, len(entries)),
	}
	for _, e := range entries {
		n.Order = append(n.Order, e.Name)
		n.Children[e.Name] = e.Node
	}
	return n
}

// File constructs a file node with size and modification timestamp (UTC ns).
func File(size, mtimeNS int64) *Node {
	return &Node{
		Kind:    z9wire.KindFile,
		Size:    size,
		MtimeNS: mtimeNS,
	}
}

type NamedNode struct {
	Name string
	Node *Node
}

func Entry(name string, node *Node) NamedNode {
	return NamedNode{Name: name, Node: node}
}

// Stats exposes atomic operation counters for zero-overhead pull verification in tests.
type Stats struct {
	SubmittedSQEs atomic.Int64
	WalkOps       atomic.Int64
	OpenReadOps   atomic.Int64
	ReadDirChunks atomic.Int64
	StatOps       atomic.Int64
	ClunkOps      atomic.Int64
}

type Options struct {
	// ChunkSize caps entries returned per OpReadDir CQE (default 2) to force multichunk streaming.
	ChunkSize int
	// OnSQE is an optional hook invoked in the async worker before each SQE (e.g. to gate/pace backpressure tests).
	OnSQE func(ctx context.Context, sqe z9ro.SQE)
}

type mountRoot struct {
	id   z9ro.MountID
	root *Node
}

type fidState struct {
	node   *Node
	mount  z9ro.MountID
	opened bool
	offset int
}

// Session implements z9ro.Session over an asynchronous worker loop.
type Session struct {
	ns        *Namespace
	opts      Options
	stats     Stats
	ctx       context.Context
	cancel    context.CancelFunc
	sqCh      chan []z9ro.SQE
	cqCh      chan z9ro.CQE
	wg        sync.WaitGroup
	closeOnce sync.Once

	mu       sync.Mutex
	fids     map[z9ro.Fid]*fidState
	nextRoot z9ro.Fid
}

// Namespace holds logical authority mounts (e.g. "local", "work").
type Namespace struct {
	mounts map[string]mountRoot
	nextID z9ro.MountID
}

func NewNamespace() *Namespace {
	return &Namespace{
		mounts: make(map[string]mountRoot),
		nextID: 1,
	}
}

func (ns *Namespace) Mount(authority string, root *Node) z9ro.MountID {
	id := ns.nextID
	ns.nextID++
	if root.Mount != 0 {
		id = root.Mount
	}
	ns.mounts[authority] = mountRoot{id: id, root: root}
	return id
}

// DefaultDemoNamespace constructs the canonical golden-scenario workspace tree
// under z9://local/work for Stage 1 verification and CLI smoke runs.
func DefaultDemoNamespace() *Namespace {
	ns := NewNamespace()
	secretDir := Dir()
	secretDir.OpenErr = z9err.New(z9err.CodePermDenied, "open directory: permission denied")

	ns.Mount("local", Dir(
		Entry("work", Dir(
			Entry("build.go", File(320, 1767268100000000000)),
			Entry("proj", Dir(
				Entry(".git", Dir(
					Entry("config", File(96, 1767268000000000000)),
				)),
				Entry("secret", secretDir),
				Entry("main.go", File(412, 1767268240000000000)),
				Entry("README.md", File(1024, 1767268300000000000)),
				Entry("internal", Dir(
					Entry("empty.go", File(0, 1767268560123456789)),
					Entry("deep", Dir(
						Entry("ignored.go", File(128, 1767268600000000000)),
					)),
				)),
			)),
		)),
	))
	return ns
}
