//go:build linux && !amd64 && !arm64

package sandbox

// auditArch: the filter of system calls is made for x86-64 and arm64 only; elsewhere Landlock holds the signals from
// its version 6 on, or nothing does.
const auditArch = 0

// firstForeignCall: no filter, no foreign calls.
const firstForeignCall = 0
