# AGENTS.md — Repository Governance & Architectural Rules

This document defines mandatory architectural boundaries, documentation rules, and development workflows for human contributors and AI agents working in the `z9` repository.

## 1. Documentation & Workflow Policy

1. **Language & Single Source of Truth (SSOT):**
   - `AGENTS.md` is authored and maintained exclusively in **English**.
   - `README.md` is authored in **English** as the **Canonical Single Source of Truth (SSOT)** and paired with a synchronized Korean translation in `README.ko.md`.
   - `README.ko.md` MUST carry a header banner stating that `README.md` is the canonical SSOT and governs in the event of any discrepancy. Any change to `README.md` MUST update `README.ko.md` in the same commit.
2. **Issue-Driven RFCs & Anti-Rot Policy:**
   - Pre-implementation architectural RFCs, protocol proposals, and utility specifications are tracked in **GitHub Issues** (in English) rather than committing speculative design trees ahead of working code.
   - Keep `README.md` concise and rot-resistant (identity, vision, core architectural pillars, and key design properties). Do not add unimplemented `Quick Start` commands, speculative directory trees, or volatile version badges before corresponding code exists.
3. **Spec-Driven Development (SDD) as an Out-of-Repo Issue Tool:**
   - Apply **Spec-Driven Development (SDD)**—defining explicit contracts, edge cases, and verification criteria prior to coding—as a working methodology to resolve Issues, **not** as permanent files stored in the repository.
   - Do NOT commit transient SDD artifacts (such as `.specs/`, `specs/`, `plans/`, `tasks.md`, or per-feature requirement/checklist files) into git. Keep working specs and plans in GitHub Issues/PRs or out-of-tree local scratch/artifact workspaces.
   - Once an Issue is resolved, durable truth MUST live in executable and self-verifying forms inside the repository: static types, deterministic unit/golden tests, concise package doc comments, and (only for repository-wide invariants) `AGENTS.md`.

## 2. Architectural Invariants & Layer Isolation

1. **Host OS Isolation:**
   - `z9` userland utilities (e.g., `internal/find`, `ls`, `grep`, `stat`) and protocol routers MUST NOT call host OS filesystem or VFS APIs directly (such as Go `os.Open`, `os.Stat`, `os.ReadDir`, `path/filepath.Walk`, or raw `golang.org/x/sys/unix` VFS calls).
   - All resource discovery and I/O in userland tools MUST pass through `z9` asynchronous session/provider interfaces.
   - Host OS syscalls (`openat2`, `getdents64`, `statx`, host Linux `io_uring` VFS operations) are strictly confined to replaceable host adaptation packages (e.g., `internal/host*`), preserving clean portability toward the native Zig kernel.
2. **Logical Namespace Authority & Location Transparency:**
   - `z9://` URI authorities represent logical mount bindings inside a process's isolated namespace table—never hardcoded physical host addresses—preserving Plan 9-style transparent interposition alongside capability sandboxing.
3. **Pure Wire Streams, Plane Separation & No `isatty` Branching:**
   - Core userland utilities MUST NOT inspect terminal state (`isatty`, `ioctl`, ANSI escape emission) to alter behavior or output format. Output must remain deterministic across interactive terminals, pipes, `/dev/null`, daemons, and test harnesses.
   - **Metadata & Control Plane (`z9wire`):** Structured pipelines exchange only passive, acyclic, predefined tagged records (`res`, `span`, `metric`, `diag`) serialized in the R7RS-small `write-simple` subset (one canonical S-expression per LF-terminated line, using R7RS `\x<hex>;` control escapes and RFC 3986 percent-encoded UTF-8/ASCII `z9://` URIs). Never pass closures, live `fid`s/descriptors, or untagged ad-hoc maps.
   - **Canonical URI & Time Rules:** Every emitted `ref.uri` MUST be a normalized, canonical absolute `z9://` URI. Every wire timestamp MUST use `int64` UTC Unix epoch nanoseconds. Unqueried metadata (`meta`) MUST be omitted rather than filled with placeholder zeros.
   - **Bulk Data Plane:** High-volume payload transfer (`cat`, raw binary/pixel surfaces) uses raw byte streams or off-heap shared-memory arenas rather than wrapping bulk chunks in S-expressions.
   - **Presentation Sinks:** Human-readable lines, aligned tables, and `-0` NUL-delimited host interop output belong exclusively to standalone sink utilities such as `z9fmt` or UI renderers.
4. **End-to-End Visibility with Zero Idle Overhead:**
   - Internal router state, in-flight SQ/CQ ring operations, mount tables, and unidirectional UI streams should be exposed as inspectable on-demand pull resources backed by lock-free state or atomic counters—avoiding eager string-formatted push logging on hot I/O paths.
5. **Control Plane vs. Data Plane Input Rules:**
   - Execution flags, predicates, and query options belong strictly to `argv` and MUST NEVER be read from `stdin` entity streams.
   - Pure source utilities (`find`, `ls`, `mounts`, `ps`) MUST NOT read `stdin`.

## 3. Naming & Host Bootstrap Hygiene

1. **Canonical Utility Naming:**
   - Read-only safety and controlled side effects are baseline invariants across `z9` inspection tools. Use clean canonical names (`find`, `ls`, `cat`, `grep`, `z9fmt`) inside `z9` packages and commands rather than `-ro` suffixes (do not name packages or tools `findro`).
2. **Host `$PATH` Isolation:**
   - During hosted Linux development, colliding binaries (`find`, `ls`, `cat`, `grep`) MUST NOT be installed into global `$PATH` directories. Build into an isolated local directory (`./bin/find`) or invoke via a subcommand dispatcher (`./bin/z9 find`).

## 4. Incremental Implementation & Testing Rules

1. **Contract & Skeleton First:**
   - Commit narrow vertical slices starting from static data types and async interfaces before wiring host adapters or wire transports.
2. **Small, Reviewable Commits (<= 300 Code Lines):**
   - Strive to keep code changes within **300 lines per commit**, excluding `import` statements/blocks, test files (`*_test.go`), and autogenerated code.
   - Every intermediate commit MUST compile cleanly and pass `go test ./...` without broken forward references.
3. **Realistic Async Mock Providers:**
   - In-memory/dummy providers used to test userland pipelines MUST preserve asynchronous chunked streaming, partial per-branch error emission (`diag` on `stderr`), and downstream backpressure cancellation (`EPIPE` / context cancellation)—never collapse streaming contracts into synchronous full-slice returns.
