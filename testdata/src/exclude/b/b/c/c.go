package c

type C struct { // want `struct with 16 pointer bytes could be 8 \(lowers GC scan-work estimate\)`
	c int
	s string
}
