#!/bin/sh
set -eu

stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
cp example/go.mod example/counter.qnt "$stage/"
go build -o "$stage/quintetto" ./cmd/quintetto
"$stage/quintetto" init "$stage/counter.qnt"
if "$stage/quintetto" init "$stage/counter.qnt"; then
    echo 'init unexpectedly accepted existing Go source' >&2
    exit 1
fi
sed -e 's/panic("implement Quint action init")/state.N = 0/' \
    -e 's/panic("implement Quint action inc")/state.N += amount/' \
    "$stage/quintetto_counter.go" > "$stage/implemented"
mv "$stage/implemented" "$stage/quintetto_counter.go"
"$stage/quintetto" generate "$stage/counter.qnt"
"$stage/quintetto" check "$stage/counter.qnt"
cd "$stage"
go test -count=1 ./...
sed 's/state.N = 0/state.N = 1/' "$stage/quintetto_counter.go" > "$stage/incorrect"
mv "$stage/incorrect" "$stage/quintetto_counter.go"
if go test -count=1 ./... > "$stage/output" 2>&1; then
    echo 'test unexpectedly accepted an incorrect initial state' >&2
    exit 1
fi
grep -F 'step 0 (init), n: got 1, want 0' "$stage/output" >/dev/null
echo 'Generated scaffold passed after implementation and caught the incorrect initial state'
