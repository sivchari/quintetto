#!/bin/sh
set -eu

stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
root=$PWD
go build -o "$stage/quintetto" ./cmd/quintetto
mkdir -p "$stage/target/lib"
cd "$stage/target"

cat > go.mod <<'EOF'
module example.com/ledger

go 1.27
EOF
go mod edit -require=github.com/sivchari/quintetto@v0.0.0 -replace=github.com/sivchari/quintetto="$root"
cat > lib/limit.qnt <<'EOF'
module limit { pure val maxEntries = 2 }
EOF
cat > lib/rules.qnt <<'EOF'
module rules {
  import limit.* from "./limit"
  pure val allowed = maxEntries
}
EOF
cat > ignored.qnt <<'EOF'
not a dependency
EOF
cat > ledger.qnt <<'EOF'
module ledger {
  import rules.* from "./lib/rules"
  // import unused.* from "./ignored"
  var account: { ledger: List[int], tags: Set[str], byName: Set[str], groups: Set[List[int]], totals: int -> int }
  var quintettoResult: { failed: bool, value: int }

  action init = all {
    account' = { ledger: List(), tags: Set("a", "b"), byName: Set("a", "b"), groups: Set(List(1), List(2)), totals: Map() },
    quintettoResult' = { failed: false, value: 0 },
  }

  action add(entry: { delta: int, tag: str }): bool =
    if (account.ledger.length() < allowed)
    all {
      account' = {
        ledger: account.ledger.append(entry.delta),
        tags: account.tags.union(Set(entry.tag)),
        byName: account.byName.union(Set(entry.tag)),
        groups: account.groups,
        totals: account.totals.put(entry.delta, entry.delta + 1),
      },
      quintettoResult' = { failed: false, value: entry.delta + 1 },
    }
    else all {
      account' = account,
      quintettoResult' = { failed: true, value: 0 },
    }

  action step = any {
    { nondet entry = Set({ delta: 1, tag: "c" }).oneOf() add(entry) },
    { nondet entry = Set({ delta: 2, tag: "d" }).oneOf() add(entry) },
  }

  invariant bounded = account.ledger.length() <= allowed
}
EOF
cat > ledger.go <<'EOF'
package ledger

import "errors"

type Entry struct {
	Delta int
	Tag string
}
type Account struct {
	Ledger []int
	Tags []string
	ByName map[string]struct{}
	Groups [][]int
	Totals map[int]int
}
type Ledger struct {
	Account Account
}
func (l *Ledger) Init() {
	l.Account = Account{
		Tags: []string{"b", "a"}, ByName: map[string]struct{}{"a": {}, "b": {}},
		Groups: [][]int{{2}, {1}}, Totals: make(map[int]int),
	}
}
func (l *Ledger) Add(entry Entry) (int, error) {
	if len(l.Account.Ledger) >= 2 {
		return 0, errors.New("ledger full")
	}
	l.Account.Ledger = append(l.Account.Ledger, entry.Delta)
	l.Account.ByName[entry.Tag] = struct{}{}
	for _, existing := range l.Account.Tags {
		if existing == entry.Tag {
			l.Account.Totals[entry.Delta] = entry.Delta + 1
			return entry.Delta + 1, nil
		}
	}
	l.Account.Tags = append([]string{entry.Tag}, l.Account.Tags...)
	l.Account.Totals[entry.Delta] = entry.Delta + 1
	return entry.Delta + 1, nil
}
EOF
"$stage/quintetto" generate --max-samples 5 --max-steps 4 --n-traces 2 --seed 9 ledger.qnt
"$stage/quintetto" check ledger.qnt
go test -count=1 ./...
grep -F 'model.Account.Tags, *step.Want.Account.Tags; !want.Equal(got)' ledger_quintetto_test.go
grep -F 'model.Account.ByName, *step.Want.Account.ByName; !want.Equal(slices.Collect(maps.Keys(got)))' ledger_quintetto_test.go
grep -F 'model.Account.Ledger, *step.Want.Account.Ledger; !slices.Equal(got, want)' ledger_quintetto_test.go
grep -F 'model.Account.Totals, *step.Want.Account.Totals; !maps.Equal(got, want)' ledger_quintetto_test.go
grep -m 1 -F '"tags": [' testdata/ledger.quintetto.json
grep -m 1 -F '"byName": [' testdata/ledger.quintetto.json
grep -m 1 -F '"#set": [' testdata/ledger.quintetto.json
cp ledger_quintetto_test.go "$stage/runner.go"
cp testdata/ledger.quintetto.json "$stage/cases.json"

grep -F '"lib/limit.qnt": "sha256:' "$stage/cases.json"
grep -F '"lib/rules.qnt": "sha256:' "$stage/cases.json"
if grep -q ignored.qnt "$stage/cases.json"; then exit 1; fi
grep -F '"maxSamples": 5' "$stage/cases.json"
grep -F '"maxSteps": 4' "$stage/cases.json"
grep -F '"nTraces": 2' "$stage/cases.json"
grep -F '"seed": "9"' "$stage/cases.json"
"$stage/quintetto" generate --max-samples 5 --max-steps 4 --n-traces 2 --seed 9 ledger.qnt
cmp "$stage/cases.json" testdata/ledger.quintetto.json
cmp "$stage/runner.go" ledger_quintetto_test.go

printf '\n// changed\n' >> lib/limit.qnt
if "$stage/quintetto" check ledger.qnt > "$stage/check.log" 2>&1; then
    echo 'check accepted stale transitive import' >&2
    exit 1
fi
grep -F 'lib/limit.qnt changed' "$stage/check.log"

cp ledger.go "$stage/correct.go"
sed 's/Tags: \[\]string{"b", "a"}/Tags: []string{"b", "b"}/' "$stage/correct.go" > ledger.go
if go test -count=1 ./... > "$stage/set.log" 2>&1; then
    echo 'test accepted duplicate set elements' >&2
    exit 1
fi
grep -m 1 -F 'record field tags: got' "$stage/set.log"
sed 's/l.Account.Totals\[entry.Delta\] = entry.Delta + 1/l.Account.Totals[entry.Delta] = entry.Delta + 2/' "$stage/correct.go" > ledger.go
if go test -count=1 ./... > "$stage/state.log" 2>&1; then
    echo 'test accepted an incorrect map value' >&2
    exit 1
fi
grep -m 1 -F 'record field totals: got' "$stage/state.log"

sed 's/return entry.Delta + 1, nil/return entry.Delta + 2, nil/' "$stage/correct.go" > ledger.go
if go test -count=1 ./... > "$stage/return.log" 2>&1; then
    echo 'test accepted an incorrect return value' >&2
    exit 1
fi
grep -m 1 -F 'return value: got' "$stage/return.log"

sed 's/return 0, errors.New("ledger full")/return 0, nil/' "$stage/correct.go" | sed '/import "errors"/d' > ledger.go
if go test -count=1 ./... > "$stage/error.log" 2>&1; then
    echo 'test accepted a missing error' >&2
    exit 1
fi
grep -m 1 -F 'want failure true' "$stage/error.log"
