# QuickPy's Python parser

QuickPy maintains this fork of [Grove's `python/` tree at `e7b607824808`](https://github.com/ludo-technologies/grove/tree/e7b607824808d8c7fd49c1ad30a619f194a0461e/python).
The parser recognizes more Python than [QuickPy supports](../../README.md#python-subset-and-host-tools).
The [bytecode compiler](../bytecode/) decides which constructs can run.
See [ADR-0003](../../docs/adr/0003-local-python-parser.md) for the nesting checks.

## Structural limits

- Tokenization: 200 combined levels of brackets and indentation, 16,384 tokens
  per logical line, and 4,300 bytes per numeric literal.
- Parsing: a separate limit of 200 active undelimited recursive productions.
- Bytecode lowering: 200 active AST nodes on the current path, including
  statements, expressions, and assignment targets.

## Contributing

Make parser changes here and add regression tests at the affected layer.
When porting upstream fixes, record the upstream commit, review the diff
against our local limits, and retain the [MIT license](LICENSE) and
[Unicode notice](../../THIRD_PARTY_NOTICES.md#unicode-data).

Run from the QuickPy root. The first command includes the checked-in CPython
token and AST golden tests. The others fuzz each stage independently.

```sh
go test ./internal/python/... ./internal/bytecode
go test ./internal/python/lexer -fuzz='^FuzzTokenize$' -fuzztime=30s
go test ./internal/python/parser -fuzz='^FuzzParse$' -fuzztime=30s
go test ./internal/bytecode -fuzz='^FuzzCompile$' -fuzztime=30s
```

To regenerate fixtures, use CPython 3.13 in a separate checkout of the
[pinned Grove revision](https://github.com/ludo-technologies/grove/tree/e7b607824808d8c7fd49c1ad30a619f194a0461e/tools).
Copy changed inputs into the corresponding `python/*/testdata/src/` directory
there and run `make golden golden-ast` at the Grove root. For the Unicode
table, run `python3 tools/unicodename/gen_names.py` there. Review the generated
diffs before copying the relevant outputs back here and rerunning the tests.

For an optional full-file AST comparison against the CPython 3.13 standard
library, set `GROVE` to the pinned checkout and run from the QuickPy root.
**The [generator](https://github.com/ludo-technologies/grove/blob/e7b607824808d8c7fd49c1ad30a619f194a0461e/tools/golden/gen_corpus.py)
deletes its output directory**, so use a fresh temporary child:

```sh
(
  set -e
  tmp=$(mktemp -d)
  stdlib=$(python3.13 -c 'import sysconfig; print(sysconfig.get_path("stdlib"))')
  python3.13 "${GROVE:?}/tools/golden/gen_corpus.py" "$stdlib" "$tmp/corpus"
  GROVE_AST_CORPUS_EXEC="$tmp/corpus" go test -count=1 -run '^TestGoldenASTExecCorpus$' ./internal/python/parser
)
```
