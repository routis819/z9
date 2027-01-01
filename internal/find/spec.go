package find

import (
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/routis819/z9/internal/z9err"
	"github.com/routis819/z9/internal/z9uri"
	"github.com/routis819/z9/internal/z9wire"
)

type ExitCode int

const (
	ExitOK           ExitCode = 0
	ExitPartialError ExitCode = 1
	ExitUsageError   ExitCode = 2
)

type Order string

const (
	OrderAny  Order = "any"
	OrderPost Order = "post"
)

// Env supplies ambient process context explicitly without touching os.Getwd or time.Now.
type Env struct {
	WorkingURI  z9uri.URI
	NowUTCNS    int64
	MaxInFlight int
}

// Spec is a passive, validated traversal configuration parsed from argv.
type Spec struct {
	MinDepth     int64
	MaxDepth     int64 // -1 means unbounded
	OneFS        bool
	AnchorTimeNS int64
	Order        Order
	KindsMask    uint16 // 0 allows all kinds
	EmitStat     bool
	Prune        *Pred
	Match        *Pred
}

func (s Spec) RequireStat() bool {
	return s.EmitStat || (s.Prune != nil && s.Prune.NeedsStat()) || (s.Match != nil && s.Match.NeedsStat())
}

func (s Spec) AllowsKind(k z9wire.ResKind) bool {
	return s.KindsMask == 0 || (s.KindsMask&kindBit(k)) != 0
}

// ParseArgs validates CLI flags, compiles pure predicates, and normalizes/deduplicates
// starting-point URIs against env.WorkingURI without touching stdin or host VFS APIs.
func ParseArgs(env Env, argv []string) (Spec, []z9uri.URI, error) {
	if !env.WorkingURI.IsValid() {
		return Spec{}, nil, z9err.New(z9err.CodeInvalidArg, "invalid working namespace URI")
	}

	fs := flag.NewFlagSet("find", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	var (
		minDepth  = fs.Int64("min-depth", 0, "minimum relative depth")
		maxDepth  = fs.Int64("max-depth", -1, "maximum relative depth (-1 = unbounded)")
		oneFS     = fs.Bool("one-fs", false, "stay within starting-point mount boundary")
		anchor    = fs.Int64("anchor-time", env.NowUTCNS, "reference UTC Unix nanosecond timestamp")
		orderStr  = fs.String("order", string(OrderAny), "emission order: any | post")
		kindsCSV  = fs.String("kinds", "", "comma-separated resource kinds")
		emitStat  = fs.Bool("stat", false, "always include (meta ...) block")
		pruneExpr = fs.String("prune", "", "pure S-expression subtree prune predicate")
		matchExpr = fs.String("match", "", "pure S-expression emission match predicate")
	)

	if err := fs.Parse(argv); err != nil {
		return Spec{}, nil, z9err.New(z9err.CodeInvalidArg, err.Error())
	}

	if *minDepth < 0 {
		return Spec{}, nil, z9err.New(z9err.CodeInvalidArg, "-min-depth must be >= 0")
	}
	if *maxDepth < -1 {
		return Spec{}, nil, z9err.New(z9err.CodeInvalidArg, "-max-depth must be >= -1")
	}

	ord := Order(*orderStr)
	if ord != OrderAny && ord != OrderPost {
		return Spec{}, nil, z9err.New(z9err.CodeInvalidArg, fmt.Sprintf("invalid -order %q (expected any or post)", *orderStr))
	}

	kindsMask, err := parseKindsMask(*kindsCSV)
	if err != nil {
		return Spec{}, nil, err
	}

	var prunePred *Pred
	if *pruneExpr != "" {
		prunePred, err = CompilePred(*pruneExpr)
		if err != nil {
			return Spec{}, nil, err
		}
	}

	matchPred := TruePred()
	if *matchExpr != "" {
		matchPred, err = CompilePred(*matchExpr)
		if err != nil {
			return Spec{}, nil, err
		}
	}

	spec := Spec{
		MinDepth:     *minDepth,
		MaxDepth:     *maxDepth,
		OneFS:        *oneFS,
		AnchorTimeNS: *anchor,
		Order:        ord,
		KindsMask:    kindsMask,
		EmitStat:     *emitStat,
		Prune:        prunePred,
		Match:        matchPred,
	}

	rawRoots := fs.Args()
	if len(rawRoots) == 0 {
		rawRoots = []string{"."}
	}

	roots := make([]z9uri.URI, 0, len(rawRoots))
	for _, raw := range rawRoots {
		u, err := z9uri.Resolve(env.WorkingURI, raw)
		if err != nil {
			return Spec{}, nil, err
		}
		roots = appendUniqueRoot(roots, u, spec.MinDepth == 0 && spec.MaxDepth == -1)
	}

	return spec, roots, nil
}

func parseKindsMask(csv string) (uint16, error) {
	if strings.TrimSpace(csv) == "" {
		return 0, nil
	}
	var mask uint16
	for _, tok := range strings.Split(csv, ",") {
		t := strings.TrimSpace(tok)
		if t == "" {
			return 0, z9err.New(z9err.CodeInvalidArg, "empty token in -kinds")
		}
		rk, ok := z9wire.ParseResKind(t)
		if !ok {
			return 0, z9err.New(z9err.CodeInvalidArg, fmt.Sprintf("unknown kind %q in -kinds", t))
		}
		mask |= kindBit(rk)
	}
	return mask, nil
}

func appendUniqueRoot(existing []z9uri.URI, cand z9uri.URI, subsumePrefixes bool) []z9uri.URI {
	candStr := cand.String()
	for i := 0; i < len(existing); i++ {
		if existing[i].String() == candStr {
			return existing
		}
		if subsumePrefixes && existing[i].Covers(cand) {
			return existing
		}
	}
	if subsumePrefixes {
		// If cand is an ancestor of any previously added root, drop the narrower descendant.
		filtered := existing[:0]
		for _, prev := range existing {
			if !cand.Covers(prev) {
				filtered = append(filtered, prev)
			}
		}
		existing = filtered
	}
	return append(existing, cand)
}
