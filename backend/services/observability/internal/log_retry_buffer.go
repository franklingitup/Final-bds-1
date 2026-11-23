package observability

import (
	"log/slog"
	"sync"
	"time"
)

// logRetryBuffer is a bounded in-memory buffer that holds failed log batches
// for a later retry attempt. When Loki is unreachable the ingest handler
// enqueues the batch here rather than dropping it immediately.
//
// Bounds:
//   - MaxLines: total number of log lines held across all buffered batches.
//     Once exceeded, the oldest batch is evicted with a warning log.
//   - MaxAge: batches older than this age are silently dropped on the next
//     drain attempt, regardless of the line count.
//
// The buffer is intentionally simple (in-process FIFO) and not durable.
// It is designed to absorb brief Loki blips; if Loki is down for longer than
// MaxAge the data is intentionally dropped rather than unboundedly growing RAM.
type logRetryBuffer struct {
	mu       sync.Mutex
	batches  []retryBatch
	lines    int // running total of log lines held
	maxLines int
	maxAge   time.Duration
	log      *slog.Logger

	// Metrics counters (monotonically increasing).
	dropped int64
	retried int64
}

type retryBatch struct {
	streams   []IngestLogEntry
	orgID     string
	lineCount int
	enqueuedAt time.Time
}

// defaultMaxLines is the maximum number of lines the buffer holds before it
// starts dropping the oldest batch. At ~200 bytes/line this is roughly 100 MB.
const defaultMaxLines = 500_000

// defaultMaxAge is the maximum age a batch may sit in the buffer before it is
// considered stale and silently dropped during the next drain.
const defaultMaxAge = 10 * time.Minute

// newLogRetryBuffer creates a buffer with the given limits.
// Zero values use package defaults.
func newLogRetryBuffer(maxLines int, maxAge time.Duration, log *slog.Logger) *logRetryBuffer {
	if maxLines <= 0 {
		maxLines = defaultMaxLines
	}
	if maxAge <= 0 {
		maxAge = defaultMaxAge
	}
	if log == nil {
		log = slog.Default()
	}
	return &logRetryBuffer{maxLines: maxLines, maxAge: maxAge, log: log}
}

// Enqueue adds streams to the retry buffer.
// If the buffer would overflow (too many lines), the oldest batch is evicted
// first and a warning is logged.
func (b *logRetryBuffer) Enqueue(orgID string, streams []IngestLogEntry) {
	lineCount := 0
	for _, s := range streams {
		lineCount += len(s.Values)
	}
	if lineCount == 0 {
		return
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	// Evict oldest batches until there is room for the new one.
	for b.lines+lineCount > b.maxLines && len(b.batches) > 0 {
		oldest := b.batches[0]
		b.batches = b.batches[1:]
		b.lines -= oldest.lineCount
		b.dropped++
		b.log.Warn("log retry buffer full: dropping oldest batch",
			"org_id", oldest.orgID,
			"dropped_lines", oldest.lineCount,
			"total_dropped", b.dropped,
			"buffer_lines", b.lines,
			"max_lines", b.maxLines,
		)
	}

	b.batches = append(b.batches, retryBatch{
		streams:    streams,
		orgID:      orgID,
		lineCount:  lineCount,
		enqueuedAt: time.Now(),
	})
	b.lines += lineCount
}

// Drain removes and returns all buffered batches that are still within MaxAge.
// Stale batches are dropped with a debug log. The returned batches should be
// re-submitted to Loki; on failure, callers should call Enqueue again.
func (b *logRetryBuffer) Drain() []retryBatch {
	b.mu.Lock()
	defer b.mu.Unlock()

	if len(b.batches) == 0 {
		return nil
	}

	now := time.Now()
	var fresh []retryBatch
	for _, batch := range b.batches {
		age := now.Sub(batch.enqueuedAt)
		if age > b.maxAge {
			b.lines -= batch.lineCount
			b.dropped++
			b.log.Debug("log retry buffer: dropping stale batch",
				"org_id", batch.orgID,
				"age", age.Round(time.Second),
				"max_age", b.maxAge,
				"lines", batch.lineCount,
			)
			continue
		}
		fresh = append(fresh, batch)
	}

	out := fresh
	b.batches = nil
	b.lines = 0
	for _, bt := range out {
		b.lines += bt.lineCount
	}
	b.retried += int64(len(out))
	return out
}

// Size returns the current number of buffered log lines (for metrics/logging).
func (b *logRetryBuffer) Size() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.lines
}

// Stats returns total dropped and retried batch counts (monotonically increasing).
func (b *logRetryBuffer) Stats() (dropped, retried int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.dropped, b.retried
}
