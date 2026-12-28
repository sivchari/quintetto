# quintetto

Generate and run Go tests from a Quint specification using deterministic simulation.

```sh
go install github.com/sivchari/quintetto/cmd/quintetto@latest
quintetto generate ./example/counter.qnt
quintetto test ./example/counter.qnt
```

## Start from a Quint specification

Place the specification in a directory without Go sources and run
`quintetto init ./counter.qnt`. The command creates an editable Go file
with the state struct and method signatures for scalar state and inputs.
Run `go mod init` if the directory is outside a Go module, then implement the
initial state in `Init` and the transitions in the action methods. Run
`quintetto test ./counter.qnt` to compare the Go implementation against the
states produced by Quint. Define invariants in Quint. The test generator
computes the expected states and writes the Go assertions.

Place a single-module specification in the Go package directory. The module
name maps to a Go struct, state variables map to exported fields and each
recorded action maps to a method. Capitalize the first letter for Go names.
The initial state is checked after calling the `Init` method on a zero-value
receiver. Choose named actions in `step` and give each Quint `nondet` choice
the name of its corresponding Go parameter.

The initial release supports integer, boolean and string inputs and state fields.
Go checks that the generated code type-checks against the package, including
whether integer literals fit the field and parameter types. Tests compare state
after every recorded action. A failed Quint invariant stops test generation.

`generate` writes a standalone Go test beside the specification. `test` uses
the same generated test via a temporary Go overlay. Both commands need Go
to load the target package. Model execution uses the embedded Quint runtime.
