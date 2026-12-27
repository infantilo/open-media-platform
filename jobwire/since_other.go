//go:build !linux

package jobwire

func sinceMs(string) int64 { return 0 }
