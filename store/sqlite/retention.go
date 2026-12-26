package sqlite

import (
	"fmt"
	"log"
	"math"
	"strings"
	"time"
)

// The defaults for new installations. Installations that already had entries
// before LogPasta 0.5.0 keep everything, unless the operator sets limits: an
// update must never delete anything by itself.
const (
	DefaultExpireAfter  = 48 * time.Hour
	DefaultMaxTotalSize = 2 * 1024 * 1024 * 1024
)

const (
	cleanupInterval = time.Minute
	// cleanupBatch keeps each deletion short, because nothing else can write to
	// the database meanwhile.
	cleanupBatch = 20
)

// creationSeconds is the time when an entry was created, in seconds since 1970.
// It has to be exactly what the index in the database contains.
const creationSeconds = "CAST(STRFTIME('%s', creation_time) AS INTEGER)"

// resolveLimits chooses the defaults for limits that the operator didn't set.
func (d *db) resolveLimits(opts Options) error {
	var limitsByDefault bool
	if err := d.ctx.QueryRow("SELECT limits_by_default FROM installation").Scan(&limitsByDefault); err != nil {
		return err
	}
	if limitsByDefault {
		d.expireAfter = DefaultExpireAfter
		d.maxTotalSize = DefaultMaxTotalSize
	}
	if opts.ExpireAfter != nil {
		d.expireAfter = *opts.ExpireAfter
	}
	if opts.MaxTotalSize != nil {
		d.maxTotalSize = *opts.MaxTotalSize
	}

	log.Printf("Storage: %s, %s", describeExpiry(d.expireAfter), describeTotalSize(d.maxTotalSize))
	if !limitsByDefault && (opts.ExpireAfter == nil || opts.MaxTotalSize == nil) {
		log.Print("NOTE: this server had pastes before LogPasta 0.5.0, so it doesn't use the default limits of new servers. " +
			"To delete old pastes and protect the disk, set LP_EXPIRE_AFTER, for example to 48h, and LP_MAX_TOTAL_SIZE, for example to 2048 (MiB). To hide this note, set both, with 0 for no limit")
	}
	var expired int
	if err := d.ctx.QueryRow("SELECT COUNT(*) FROM entries WHERE "+creationSeconds+" <= ?", d.expiredUntil()).Scan(&expired); err != nil {
		return err
	}
	if expired > 0 {
		log.Printf("Expired pastes: %d. LogPasta starts deleting them in one minute", expired)
	}
	return nil
}

func describeExpiry(expireAfter time.Duration) string {
	if expireAfter == 0 {
		return "pastes never expire"
	}
	text := expireAfter.String()
	if strings.HasSuffix(text, "m0s") {
		text = strings.TrimSuffix(text, "0s")
	}
	if strings.HasSuffix(text, "h0m") {
		text = strings.TrimSuffix(text, "0m")
	}
	return "pastes expire after " + text
}

func describeTotalSize(maxTotalSize int64) string {
	if maxTotalSize == 0 {
		return "no limit for the size of all pastes together"
	}
	return fmt.Sprintf("up to %d MiB for all pastes together", maxTotalSize/1024/1024)
}

// expiredUntil returns the creation time, in seconds since 1970, of the newest
// entries that have expired.
func (d *db) expiredUntil() int64 {
	if d.expireAfter == 0 {
		return math.MinInt64
	}
	return d.now().Add(-d.expireAfter).Unix()
}

// deleteExpiredRegularly runs until the database closes.
func (d *db) deleteExpiredRegularly() {
	defer close(d.cleanupDone)
	ticker := time.NewTicker(cleanupInterval)
	defer ticker.Stop()
	for {
		select {
		case <-d.closing:
			return
		case <-ticker.C:
			if deleted, err := d.deleteExpired(); err != nil {
				log.Printf("failed to delete expired entries: %v", err)
			} else if deleted > 0 {
				log.Printf("Expired pastes deleted: %d", deleted)
			}
		}
	}
}

// deleteExpired deletes all expired entries. SQLite uses their space for new
// entries, but the database file doesn't get smaller.
func (d *db) deleteExpired() (deleted int64, err error) {
	for {
		result, err := d.ctx.Exec(`
		DELETE FROM entries
		WHERE id IN (
			SELECT id FROM entries
			WHERE `+creationSeconds+` <= ?
			LIMIT ?)`, d.expiredUntil(), cleanupBatch)
		if err != nil {
			return deleted, err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return deleted, err
		}
		deleted += n
		if n < cleanupBatch {
			return deleted, nil
		}
		select {
		case <-d.closing:
			return deleted, nil
		default:
		}
	}
}

// totalSize returns how much of the database is in use. Space that deleted
// entries left behind doesn't count, because new ones reuse it.
func (d *db) totalSize() (int64, error) {
	var size int64
	err := d.ctx.QueryRow(`
	SELECT (page_count - freelist_count) * page_size
	FROM pragma_page_count, pragma_freelist_count, pragma_page_size`).Scan(&size)
	return size, err
}
