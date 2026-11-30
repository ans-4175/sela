//go:build windows

package cli

import "errors"

func writeDriveOutput(string, []byte) error {
	return errors.New("Drive local output unavailable on Windows until protected storage support is implemented")
}
