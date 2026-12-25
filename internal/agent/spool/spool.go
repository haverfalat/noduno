package spool

import (
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	bolt "go.etcd.io/bbolt"
)

var eventsBucket = []byte("events")

type Queue[T any] struct {
	mu       sync.Mutex
	path     string
	maxItems int
}

func New[T any](path string, maxItems int) *Queue[T] {
	if maxItems <= 0 {
		maxItems = 5000
	}
	return &Queue[T]{path: path, maxItems: maxItems}
}

func DefaultAgentEventPath() string {
	if runtime.GOOS == "windows" {
		base := os.Getenv("ProgramData")
		if base == "" {
			base = os.TempDir()
		}
		return filepath.Join(base, "Noduno", "events_spool.db")
	}
	if os.Geteuid() == 0 {
		return "/var/lib/noduno/events_spool.db"
	}
	if cfg, err := os.UserConfigDir(); err == nil && cfg != "" {
		return filepath.Join(cfg, "noduno", "events_spool.db")
	}
	return filepath.Join(os.TempDir(), "noduno_events_spool.db")
}

func (q *Queue[T]) openDB() (*bolt.DB, error) {
	if err := os.MkdirAll(filepath.Dir(q.path), 0o755); err != nil {
		return nil, err
	}
	return bolt.Open(q.path, 0o600, &bolt.Options{Timeout: 2 * time.Second})
}

func (q *Queue[T]) Enqueue(items []T) error {
	if len(items) == 0 {
		return nil
	}
	q.mu.Lock()
	defer q.mu.Unlock()

	db, err := q.openDB()
	if err != nil {
		return err
	}
	defer db.Close()

	return db.Update(func(tx *bolt.Tx) error {
		b, err := tx.CreateBucketIfNotExists(eventsBucket)
		if err != nil {
			return err
		}
		for _, item := range items {
			seq, err := b.NextSequence()
			if err != nil {
				return err
			}
			raw, err := json.Marshal(item)
			if err != nil {
				continue
			}
			var key [8]byte
			binary.BigEndian.PutUint64(key[:], seq)
			if err := b.Put(key[:], raw); err != nil {
				return err
			}
		}

		total := 0
		c := b.Cursor()
		for k, _ := c.First(); k != nil; k, _ = c.Next() {
			total++
		}
		excess := total - q.maxItems
		if excess > 0 {
			for k, _ := c.First(); k != nil && excess > 0; k, _ = c.Next() {
				_ = b.Delete(k)
				excess--
			}
		}
		return nil
	})
}

func (q *Queue[T]) Flush(batchSize int, send func([]T) error) error {
	if batchSize <= 0 {
		batchSize = 80
	}
	q.mu.Lock()
	defer q.mu.Unlock()

	if _, err := os.Stat(q.path); os.IsNotExist(err) {
		return nil
	}
	db, err := q.openDB()
	if err != nil {
		return err
	}
	defer db.Close()

	for {
		var keys [][]byte
		var batch []T
		err := db.View(func(tx *bolt.Tx) error {
			b := tx.Bucket(eventsBucket)
			if b == nil {
				return nil
			}
			c := b.Cursor()
			for k, v := c.First(); k != nil && len(batch) < batchSize; k, v = c.Next() {
				var item T
				if json.Unmarshal(v, &item) == nil {
					kCopy := append([]byte(nil), k...)
					keys = append(keys, kCopy)
					batch = append(batch, item)
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
		if len(batch) == 0 {
			return nil
		}
		if err := send(batch); err != nil {
			return err
		}
		if err := db.Update(func(tx *bolt.Tx) error {
			b := tx.Bucket(eventsBucket)
			if b == nil {
				return nil
			}
			for _, k := range keys {
				if err := b.Delete(k); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
}
