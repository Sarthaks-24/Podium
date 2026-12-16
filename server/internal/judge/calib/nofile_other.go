//go:build !linux

package calib

// RaiseNoFile is a no-op outside Linux.
func RaiseNoFile(uint64) func() { return func() {} }
