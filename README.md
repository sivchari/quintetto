# quintetto

Generate and run Go tests from a Quint specification using deterministic simulation.

```sh
go install github.com/sivchari/quintetto/cmd/quintetto@latest
quintetto generate ./counter.qnt
go test ./...
```

## Start from a Quint specification

Place the specification in a directory without Go sources and run
`quintetto init ./counter.qnt`. The command creates an editable Go file
with the state struct and method signatures for supported state and inputs.
Run `go mod init` if the directory is outside a Go module, then implement the
initial state in `Init` and the transitions in the action methods. Define
invariants in Quint. Run `quintetto generate ./counter.qnt` followed by
`go test ./...` to compare the implementation with the expected states
computed by Quint.

Place the entry specification in the Go package directory. Imports can refer
to other Quint files relative to the importing file. The entry module name
maps to a Go struct, state variables map to exported fields and each
recorded action maps to a method. Capitalize the first letter for Go names.
The initial state is checked after calling the `Init` method on a zero-value
receiver. Choose named actions in `step` and give each Quint `nondet` choice
the name of its corresponding Go parameter.

Quint integers, booleans and strings map to the corresponding Go types.
Records map to Go structs by field name or JSON tag. Lists and tuples map
to slices or arrays, maps to Go maps, and sets to slices, arrays or
`map[T]struct{}`. Sets compare without regard to order. A failed Quint invariant
stops test generation.

For set comparisons backed by a slice or map of supported scalar elements,
the generated test uses `quintetto.Set[T].Equal`.
Add the Quintetto module to the Go project with
`go get github.com/sivchari/quintetto@latest` when using these generated
comparisons. Use the same release for the CLI and the Go dependency.

To check returns, declare a Quint state variable named `quintettoResult` with
fields `failed: bool` and `value`. Update it with the expected result in the
action. In such a model, replayed operations after initialization must return
a value, an error, or both. The runner treats the variable as test metadata and
compares value returns and
the presence of a Go error. When `failed` is true, a Go method returning
`(T, error)` can return any value alongside the error.

Use flags before the specification path to choose the simulation budget.
The saved JSON records these settings so a generation can be repeated.

```sh
quintetto generate --max-samples 64 --max-steps 30 --n-traces 16 --seed 42 ./counter.qnt
```

Both `generate` and `test` accept `--backend rust` to run the official Rust
evaluator compiled into the Go binary. TypeScript remains the default to keep
existing fixtures reproducible. The two evaluators can sample different traces
from a seed. Replay with `go test` needs neither evaluator.

The defaults are 16 samples, at most 20 steps, up to 16 retained traces (or
the sample limit if lower) and seed 42. Use `--main` to select a module in an
entry file with multiple modules.

`generate` writes a standalone Go test beside the specification and its traces
to `testdata/counter.quintetto.json`. The test embeds the JSON when Go compiles
it. Commit both artifacts. Changes to traces
and expected values produce JSON diffs while the Go bindings stay the same.

Run these commands in CI to check freshness and execute the saved cases.

```sh
quintetto check ./counter.qnt
go test ./...
```

`check` compares the saved hashes of the entry file and its transitive imports
with the current sources and requires both artifacts. It reads files without running Quint. Go tests use
the committed JSON, including while a specification is being edited.

The one-shot `quintetto test` command remains available. It runs freshly
sampled traces from temporary files.
