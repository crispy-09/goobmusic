//go:build !darwin

package netpath

func watch(func(bool)) (func(), bool) { return func() {}, false }
