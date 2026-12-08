//go:build unix

package parser

import "syscall"

// A regular file may turn into a named pipe between Lstat and OpenFile.
const workspaceReadFlag = syscall.O_NONBLOCK
