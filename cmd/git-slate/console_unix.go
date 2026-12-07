//go:build !windows

package main

func setupConsoleUTF8() func() {
	return func() {}
}
