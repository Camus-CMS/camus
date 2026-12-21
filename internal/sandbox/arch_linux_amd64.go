package sandbox

import "golang.org/x/sys/unix"

// auditArch is the architecture of the calls the filter of system calls lets through (seccomp_data.arch).
const auditArch = unix.AUDIT_ARCH_X86_64

// firstForeignCall is the first number of a call of the x32 ABI (__X32_SYSCALL_BIT), which the filter refuses.
const firstForeignCall = 0x40000000
