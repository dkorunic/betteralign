package a

type A struct { // want `struct with 16 pointer bytes could be 8 \(lowers GC scan-work estimate\)`
	a int
	s string
}
