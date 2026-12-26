package proc

// ChildEnv is the environment a herdr child gets when its client carries none (nil: the process's). The package
// that knows the dispatch's exports sets it.
var ChildEnv = func() []string { return nil }
