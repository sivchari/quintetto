package main

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestMarshalFixturePreservesEmptyResultValues(t *testing.T) {
	t.Parallel()

	for _, value := range []string{`""`, `[]`, `{}`} {
		data, err := marshalFixture(fixture{Traces: [][]fixtureStep{{{
			Result: &fixtureResult{Value: json.RawMessage(value)},
		}}}})
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(data, []byte(`"value": `+value)) {
			t.Errorf("result value %s was lost in %s", value, data)
		}
	}
}
