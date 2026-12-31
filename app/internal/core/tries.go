package core

import (
	"context"
	"time"
)

// CountTry adds to a count that all copies of the web app share, and returns it. With add 0 it only looks.
func (c *Core) CountTry(ctx context.Context, name, key string, add int, window time.Duration) (n int, err error) {
	hash := c.keys.SubjectHash("try:" + name + ":" + key)
	if add == 0 {
		err = c.db.QueryRow(ctx, `select coalesce((select n from tries where name = $1 and key_hash = $2 and resets_at > now()), 0)`, name, hash).Scan(&n)
		return n, err
	}
	err = c.db.QueryRow(ctx, `insert into tries (name, key_hash, n, resets_at) values ($1, $2, $3, now() + make_interval(secs => $4))
		on conflict (name, key_hash) do update set
			n = case when tries.resets_at > now() then tries.n else 0 end + excluded.n,
			resets_at = case when tries.resets_at > now() then tries.resets_at else excluded.resets_at end
		returning n`, name, hash, add, window.Seconds()).Scan(&n)
	return n, err
}
