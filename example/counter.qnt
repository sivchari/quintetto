module counter {
  var n: int
  action init = n' = 0
  action inc(amount: int): bool = n' = n + amount
  action step = any {
    { nondet amount = Set(2, 3).oneOf() inc(amount) },
    { nondet amount = Set(1).oneOf() inc(amount) },
  }
  invariant positive = n >= 0
}
