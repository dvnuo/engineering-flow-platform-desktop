//go:build !windows && !darwin

package usage

// machineID is unknown where Spark is not built to run: the id is random.
func machineID() string { return "" }
