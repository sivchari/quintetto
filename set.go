package quintetto

// Set is a fixture's unordered collection of distinct elements.
type Set[T comparable] []T

// Equal reports whether other contains exactly the expected elements.
// Repeated elements in either operand cause the comparison to fail.
func (s Set[T]) Equal(other []T) bool {
	if len(s) != len(other) {
		return false
	}
	remaining := make(map[T]struct{}, len(s))
	for _, item := range s {
		remaining[item] = struct{}{}
	}
	for _, item := range other {
		if _, present := remaining[item]; !present {
			return false
		}
		delete(remaining, item)
	}
	return true
}
