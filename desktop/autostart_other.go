//go:build !windows

package main

func setAutoStart(bool) error {
	return nil
}
