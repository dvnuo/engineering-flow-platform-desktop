package hosttools

// Alive says whether a process is still running, for the tests outside the package.
var Alive = alive

// HowTested says how a connector is tried on this computer.
func HowTested(c Connector) string { return c.test() }
