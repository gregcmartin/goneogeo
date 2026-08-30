package romset

import "sort"

// Coverage summarises how many known cartridges a build can run, grouped by
// the protection each one uses.
type Coverage struct {
	Total     int
	Supported int
	ByCart    map[string]int
	Unhandled map[string][]string
}

// Survey counts the database against a predicate that reports whether a
// cartridge type is implemented.
func Survey(supported func(cart string) bool) Coverage {
	c := Coverage{ByCart: map[string]int{}, Unhandled: map[string][]string{}}
	for name, g := range gameDB {
		c.Total++
		c.ByCart[g.Cart]++
		if supported(g.Cart) {
			c.Supported++
		} else {
			c.Unhandled[g.Cart] = append(c.Unhandled[g.Cart], name)
		}
	}
	for k := range c.Unhandled {
		sort.Strings(c.Unhandled[k])
	}
	return c
}
