// Package netpath tells whether the network in use is metered (macOS: Network.framework's path is "expensive",
// such as a phone's hotspot or cellular, or "constrained", Low Data Mode). Other systems can't tell here.
package netpath

// Watch calls fn with whether the network is metered now and on every change, until stop is called. ok is false
// where the system can't tell (fn is then never called).
func Watch(fn func(metered bool)) (stop func(), ok bool) { return watch(fn) }
