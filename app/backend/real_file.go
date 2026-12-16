package main

import (
	"io"
	"os"
)

// fileHandle is the minimal read interface used by the Caddyfile parser.
type fileHandle interface {
	io.Reader
	Close() error
	Stat() (os.FileInfo, error)
}

var openFile = func(path string) (fileHandle, error) {
	return os.Open(path)
}
