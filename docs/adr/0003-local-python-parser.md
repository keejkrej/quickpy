# ADR-0003: Maintain a local fork of Grove's Python parser

- **Status:** accepted
- **Date:** 2026-12-18

## Decision

We will maintain [Grove's Python parser in QuickPy](../../internal/python/README.md)
because the default engine needs to limit work inside the lexer and recursive
parser before bytecode generation begins.

## Why

With Grove as a Go dependency, QuickPy had to lex some inputs twice to check
complexity and had no direct control over parser recursion. The fork lets
us check token complexity while lexing once and limit recursive parsing
separately. We take responsibility for reviewing and porting upstream fixes.

A parser can build a deep tree in a loop: each `+` in `1 + 1 + 1 + …` adds a
level without adding parentheses. The compiler therefore also limits depth
as it lowers the syntax tree to bytecode. Pydantic Monty's structural checks in
[`parse.rs`](https://github.com/pydantic/monty/blob/3f9f65c115bb57b968f4817f1b61a0d583bda789/crates/monty/src/parse.rs)
and [`source_nesting.rs`](https://github.com/pydantic/monty/blob/3f9f65c115bb57b968f4817f1b61a0d583bda789/crates/monty/src/source_nesting.rs)
inspired this design. No Monty code was copied.

## Looks like a bug when

An unusually deep expression that previously compiled may now fail before
the VM runs, even with a large instruction budget. `Resume` applies the same
checks when it recompiles stored source. These checks do not bound total
compiler memory or CPU time.
