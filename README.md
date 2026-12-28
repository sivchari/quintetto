# quintetto

Generate and run Go tests from a Quint specification using deterministic simulation.

```sh
go install github.com/sivchari/quintetto/cmd/quintetto@latest
quintetto generate ./example/counter.qnt
quintetto test ./example/counter.qnt
```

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
