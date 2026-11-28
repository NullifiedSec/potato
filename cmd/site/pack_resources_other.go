//go:build !linux

package main

func memoryHeadroom() int64 { return -1 }
