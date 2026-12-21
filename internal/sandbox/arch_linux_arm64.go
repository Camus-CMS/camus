package sandbox

import "golang.org/x/sys/unix"

// auditArch is the architecture of the calls the filter of system calls lets through (seccomp_data.arch).
const auditArch = unix.AUDIT_ARCH_AARCH64

// firstForeignCall: arm64 has no second ABI in the same architecture.
const firstForeignCall = 0
