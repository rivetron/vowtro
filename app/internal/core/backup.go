package core

import (
	"context"
	"time"
)

// Backup is how the last backup went. The backup container writes it, see internal/backup.
type Backup struct {
	// At is when the last try ended, and Success when the last good one did.
	At      time.Time  `json:"at"`
	Success *time.Time `json:"success"`
	Error   string     `json:"error"`
	// Bytes is its size, and Tried how many evidence entries were read back from it. It is empty when
	// trying out is switched off, and 0 on an installation that is still new.
	Bytes int64  `json:"bytes"`
	Tried *int64 `json:"tried"`
	// Away means that a copy went to storage somewhere else.
	Away bool `json:"away"`
}

const backupKey = "last_backup"

// Install names this installation. The same name stands in its licence.
func (c *Core) Install() string { return c.keys.Install() }

// LastBackup returns nothing where Vowtro makes no backups itself.
func (c *Core) LastBackup(ctx context.Context) (*Backup, error) {
	return getSetting[*Backup](ctx, c, backupKey, nil)
}
