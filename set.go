package quintetto

import "maps"

// Set is a fixture's unordered collection of distinct elements.
// It uses a JSON array when it is decoded by encoding/json/v2.
type Set[T comparable] []T

// Equal reports whether other contains exactly the expected elements.
// Repeated elements in either operand cause the comparison to fail.
func (s Set[T]) Equal(other []T) bool {
	return len(s) == len(other) && s.EqualMap(members(other))
}

// EqualMap reports whether other contains exactly the expected elements.
func (s Set[T]) EqualMap(other map[T]struct{}) bool {
	return len(s) == len(other) && maps.Equal(members(s), other)
}

func members[T comparable](items []T) map[T]struct{} {
	result := make(map[T]struct{}, len(items))
	for _, item := range items {
		result[item] = struct{}{}
	}
	return result
}
