//go:build !windows

package audit

import "os"

func privateOSCDir() (string, error) {
	return os.MkdirTemp("", "yearning-osc-")
}
