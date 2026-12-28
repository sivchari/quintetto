package counter

type Counter struct {
	N int
}

func (c *Counter) Init() {
	c.N = 0
}

func (c *Counter) Inc(amount int) {
	c.N += amount
}
