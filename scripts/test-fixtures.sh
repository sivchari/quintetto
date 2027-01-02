#!/bin/sh
set -eu

stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
cp -R example "$stage/target"
go build -o "$stage/quintetto" ./cmd/quintetto

cd "$stage/target"
"$stage/quintetto" check counter.qnt
go test ./...
cp counter_quintetto_test.go "$stage/runner.go"
cp testdata/counter.quintetto.json "$stage/cases.json"

# Changing the simulation budget only changes the recorded cases.
"$stage/quintetto" generate --max-samples 2 --max-steps 3 counter.qnt
grep -F '"maxSamples": 2' testdata/counter.quintetto.json
grep -F '"maxSteps": 3' testdata/counter.quintetto.json
cmp "$stage/runner.go" counter_quintetto_test.go
go test -count=1 ./...

# A generation with the same inputs must leave both files identical.
"$stage/quintetto" generate counter.qnt
cmp "$stage/runner.go" counter_quintetto_test.go
cmp "$stage/cases.json" testdata/counter.quintetto.json
grep -F '//go:embed "testdata/counter.quintetto.json"' counter_quintetto_test.go
if grep -Eq 'quintetto(Decode|Compare|List|Set|Map|Record)Counter' counter_quintetto_test.go; then
    echo 'scalar-only replay includes a value helper' >&2
    exit 1
fi

sed 's/"n": 0/"n": null/' "$stage/cases.json" > testdata/counter.quintetto.json
if go test -count=1 ./... > "$stage/null.log" 2>&1; then
    echo 'test accepted a null expected value as zero' >&2
    exit 1
fi
grep -m 1 -F '(init), n: missing Quint value' "$stage/null.log"
cp "$stage/cases.json" testdata/counter.quintetto.json

# A changed specification makes the cases stale, but Go still replays them.
sed "s/n + amount/n + amount + 1/" counter.qnt > "$stage/edited.qnt"
mv "$stage/edited.qnt" counter.qnt
if "$stage/quintetto" check counter.qnt > "$stage/check.log" 2>&1; then
    echo 'check unexpectedly accepted a changed specification' >&2
    exit 1
fi
grep -F 'run quintetto generate' "$stage/check.log"
go test -count=1 ./...
cmp "$stage/cases.json" testdata/counter.quintetto.json

# Updating expectations changes only JSON and exposes the old Go behavior.
"$stage/quintetto" generate counter.qnt
"$stage/quintetto" check counter.qnt
cmp "$stage/runner.go" counter_quintetto_test.go
if cmp -s "$stage/cases.json" testdata/counter.quintetto.json; then
    echo 'specification changes did not update JSON' >&2
    exit 1
fi
if go test -count=1 ./... > "$stage/test.log" 2>&1; then
    echo 'Go tests unexpectedly accepted the old implementation' >&2
    exit 1
fi
grep -m 1 -F '(inc), n: got' "$stage/test.log"

# One-shot tests still use freshly generated, temporary cases.
mv testdata/counter.quintetto.json "$stage/updated.json"
if "$stage/quintetto" test counter.qnt > "$stage/oneshot.log" 2>&1; then
    echo 'one-shot testing unexpectedly accepted the old implementation' >&2
    exit 1
fi
grep -m 1 -F '(inc), n: got' "$stage/oneshot.log"
mv "$stage/updated.json" testdata/counter.quintetto.json

mv counter_quintetto_test.go "$stage/removed.go"
if "$stage/quintetto" check counter.qnt > "$stage/missing.log" 2>&1; then
    echo 'check unexpectedly accepted a missing Go runner' >&2
    exit 1
fi
grep -F 'run quintetto generate' "$stage/missing.log"
