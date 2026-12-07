//go:build !windows

package main

import "errors"

func updateRevealPath(string) error { return errors.New("Update file reveal is available on Windows") }
