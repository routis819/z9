# z9

A Plan 9-inspired asynchronous distributed operating system.

> **Language:** **English (Canonical SSOT)** | [한국어 번역본](README.ko.md)

## Vision

- Build a Plan 9 and Inferno-inspired distributed operating system that unifies local and remote resources into an asynchronous URI namespace (`z9://...`), where URI authorities represent logical per-process mount bindings rather than hardcoded physical hosts.
- Replace legacy POSIX VFS assumptions with explicit per-process namespace isolation, controlled side effects, and deterministic structured stream pipelines.
- Bootstrap as a hosted userspace resource router to validate wire contracts and core tooling early, before progressively descending into a dedicated native kernel.

## Core Architecture

- **Queue-Driven Async I/O:** An `io_uring`-inspired submission and completion ring model—paired with off-heap shared-memory arenas rather than raw virtual pointers—serves as the primary I/O and IPC substrate across system and service boundaries.
- **Modernized 9P Resource Protocol:** Retains Plan 9's hierarchical, per-process mountable namespaces while eliminating synchronous round-trip bottlenecks via client-allocated handle (`fid`) batching, multishot stream subscriptions, and asynchronous cancellation.
- **Three-Tier Execution Stack:** Enforces clear boundaries across low-level kernel and memory primitives (**Zig**), userspace routers and core services (**Go**), and structured interactive pipelines (**Scheme shell**).
- **Unidirectional Remote UI:** Streams state over the resource protocol to a minimal, OS-independent reference renderer paired with a bundled reference font, delivering predictable local and remote interfaces without heavyweight host GUI toolkits.

## Key Design Properties

- **End-to-End Visibility:** Favors inspectable explicit state over opaque black boxes across every layer—from human-readable yet statically structured R7RS wire records (`z9wire`) and per-process mount tables, to on-demand pull resources that expose in-flight async queues and UI streams with zero idle logging overhead.
- **Visibility Without Performance Compromise:** Separates the structured metadata and control plane (canonical single-line S-expressions) from the bulk data plane (raw byte streams and zero-copy shared arenas), amortizing IPC hops through batched ring doorbells and static `Stat` suppression.
- **Capability Sandboxing by Construction:** With no ambient global VFS and no live handles or closures passed across pipelines, spawning a process with a restricted namespace view achieves fine-grained sandboxing at ordinary process creation cost.

## Development & Governance

Architectural invariants, host isolation boundaries, and agent workflow rules are defined in [AGENTS.md](AGENTS.md). Active RFCs and component design specifications are tracked in GitHub Issues.
