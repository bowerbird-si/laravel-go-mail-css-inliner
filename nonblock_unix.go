//go:build unix

package mailcssinliner

import "syscall"

const openNonblockFlag = syscall.O_NONBLOCK
