package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/sivchari/go-quint"
)

func fixtureValue(value quint.Value) (json.RawMessage, error) {
	if n, err := quint.BigInt(value); err == nil {
		return json.RawMessage(n.String()), nil
	}
	if len(value) == 0 {
		return nil, fmt.Errorf("missing Quint value")
	}
	switch value[0] {
	case '[':
		var list []json.RawMessage
		if err := json.Unmarshal(value, &list); err != nil {
			return nil, err
		}
		return fixtureList(list)
	case '{':
		var record map[string]json.RawMessage
		if err := json.Unmarshal(value, &record); err != nil {
			return nil, err
		}
		for _, marker := range []string{"#set", "#tup", "#map"} {
			if payload, ok := record[marker]; ok && len(record) == 1 {
				var list []json.RawMessage
				if err := json.Unmarshal(payload, &list); err != nil {
					return nil, err
				}
				if marker != "#tup" {
					encoded, err := fixtureUnordered(list)
					if err != nil {
						return nil, err
					}
					return json.Marshal(map[string]json.RawMessage{marker: encoded})
				}
				return fixtureList(list)
			}
		}
		for key, field := range record {
			normalized, err := fixtureValue(field)
			if err != nil {
				return nil, fmt.Errorf("record field %q: %w", key, err)
			}
			record[key] = normalized
		}
		return json.Marshal(record)
	default:
		var decoded any
		if err := json.Unmarshal(value, &decoded); err != nil {
			return nil, err
		}
		switch decoded.(type) {
		case string, bool:
			return value, nil
		default:
			return nil, fmt.Errorf("unsupported Quint value %s", value)
		}
	}
}

func fixtureList(list []json.RawMessage) (json.RawMessage, error) {
	for i, item := range list {
		normalized, err := fixtureValue(item)
		if err != nil {
			return nil, err
		}
		list[i] = normalized
	}
	return json.Marshal(list)
}

func fixtureSet(payload json.RawMessage) (json.RawMessage, error) {
	var items []json.RawMessage
	if err := json.Unmarshal(payload, &items); err != nil {
		return nil, err
	}
	return fixtureUnordered(items)
}

func fixtureUnordered(items []json.RawMessage) (json.RawMessage, error) {
	for index, item := range items {
		normalized, err := fixtureValue(item)
		if err != nil {
			return nil, err
		}
		items[index] = normalized
	}
	slices.SortFunc(items, func(a, b json.RawMessage) int { return bytes.Compare(a, b) })
	return json.Marshal(items)
}

func fixtureMapObject(payload json.RawMessage, integerKeys bool) (json.RawMessage, error) {
	var entries [][]json.RawMessage
	if err := json.Unmarshal(payload, &entries); err != nil {
		return nil, err
	}
	object := make(map[string]json.RawMessage, len(entries))
	for _, entry := range entries {
		if len(entry) != 2 {
			return nil, fmt.Errorf("invalid Quint map entry")
		}
		var key string
		if integerKeys {
			n, err := quint.BigInt(entry[0])
			if err != nil {
				return nil, fmt.Errorf("map key: %w", err)
			}
			key = n.String()
		} else if err := json.Unmarshal(entry[0], &key); err != nil {
			return nil, fmt.Errorf("map key: %w", err)
		}
		if _, duplicate := object[key]; duplicate {
			return nil, fmt.Errorf("duplicate Quint map key %q", key)
		}
		value, err := fixtureValue(entry[1])
		if err != nil {
			return nil, fmt.Errorf("map entry %q: %w", key, err)
		}
		object[key] = value
	}
	return json.Marshal(object)
}
