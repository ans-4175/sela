//go:build windows

package cli

import "errors"

func writePrivateOutput(string, []byte) error {
	return errors.New("Local file output unavailable on Windows until protected storage support is implemented")
}
