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
with the state struct and method signatures for scalar state and inputs.
Run `go mod init` if the directory is outside a Go module, then implement the
initial state in `Init` and the transitions in the action methods. Define
invariants in Quint. Run `quintetto generate ./counter.qnt` followed by
`go test ./...` to compare the implementation with the expected states
computed by Quint.

Place a single-module specification in the Go package directory. The module
name maps to a Go struct, state variables map to exported fields and each
recorded action maps to a method. Capitalize the first letter for Go names.
The initial state is checked after calling the `Init` method on a zero-value
receiver. Choose named actions in `step` and give each Quint `nondet` choice
the name of its corresponding Go parameter.

Supported inputs and state fields are integers, booleans and strings. Tests
decode values into the corresponding Go types and compare state after every
recorded action. A failed Quint invariant stops test generation.

`generate` writes a standalone Go test beside the specification and its traces
to `testdata/counter.quintetto.json`. Commit both artifacts. Changes to traces
and expected values produce JSON diffs while the Go bindings stay the same.

Run these commands in CI to check freshness and execute the saved cases.

```sh
quintetto check ./counter.qnt
go test ./...
```

`check` compares the saved source hash with the current specification and
requires both artifacts. It reads files without running Quint. Go tests use
the committed JSON, including while a specification is being edited.

The one-shot `quintetto test` command remains available. It runs freshly
sampled traces from temporary files.
