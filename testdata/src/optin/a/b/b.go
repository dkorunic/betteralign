package b

// betteralign:check
type B struct { // want `struct with 16 pointer bytes could be 8 \(lowers GC scan-work estimate\)`
	b int
	s string
}
