# ADR-0002: Resumable bytecode is the default engine

- **Status:** accepted
- **Date:** 2026-12-18

## Decision

We will compile a Python subset to QuickPy bytecode and run it in a Go VM by
default because resuming a script requires control over the program counter,
live data, and the point at which a host call takes effect.

## Why

Replaying source from the beginning can repeat a tool's side effects or take
a different branch after an external input changes. Serializing just the WASM
linear memory misses execution context held by the engine and host. Capturing
a whole live instance would tie recovery to wazero and MicroPython internals.

With explicit frames and a heap, the VM can save a continuation at an
instruction boundary or while waiting for one durable tool. Restoring a pending
call invokes `Wait` again with the saved handle and call key. A crash between
`Start` and saving the continuation can still leave an external effect behind.
The host must handle retries and prevent replay of saved continuations.

The trade-off is a smaller language and library surface. An explicit `Artifact`
selects the MicroPython/WASM compatibility engine for scripts that need its
features. Automatic fallback would silently change the available capabilities,
limits, and ability to suspend partway through a script.

## Looks like a bug when

A script using MicroPython's `asyncio.gather` works with an artifact but fails
on the default engine. The Go VM supports one outstanding host call. A resumed
durable tool may also see several `Wait` calls for the same key; issuing a new
`Start` for that saved pending call would be a bug.
