//go:build !unix

package plugin

import "errors"

func syscallMkfifo(string) error { return errors.New("no FIFO") }
