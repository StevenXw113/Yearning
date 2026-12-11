package logic

import "io"

// SetStatusWriter must be called before Migrate.
func (mgtr *Migrator) SetStatusWriter(writer io.Writer) {
	if writer == nil {
		writer = io.Discard
	}
	mgtr.statusWriter = writer
}
