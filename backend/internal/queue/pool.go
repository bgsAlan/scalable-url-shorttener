package queue

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
)

// Job represents a unit of asynchronous background work.
type Job struct {
	Name string
	Run  func(ctx context.Context)
}

// Stats captures live worker pool telemetry.
type Stats struct {
	Workers    int    `json:"workers"`
	Capacity   int    `json:"capacity"`
	QueueDepth int    `json:"queueDepth"`
	Enqueued   uint64 `json:"enqueued"`
	Processed  uint64 `json:"processed"`
	Dropped    uint64 `json:"dropped"`
	Panics     uint64 `json:"panics"`
}

// Pool is a bounded, panic-safe message queue and background worker pool.
// When the queue is full, Enqueue drops the job non-blockingly so hot HTTP paths never stall.
type Pool struct {
	name      string
	workers   int
	capacity  int
	jobTimeout time.Duration
	jobs      chan Job
	logger    *slog.Logger

	mu      sync.RWMutex
	started bool
	closed  bool
	wg      sync.WaitGroup

	enqueued  atomic.Uint64
	processed atomic.Uint64
	dropped   atomic.Uint64
	panics    atomic.Uint64
}

func NewPool(name string, workers, capacity int, jobTimeout time.Duration, logger *slog.Logger) *Pool {
	if workers < 1 {
		workers = 4
	}
	if capacity < 1 {
		capacity = 256
	}
	if jobTimeout <= 0 {
		jobTimeout = 10 * time.Second
	}
	return &Pool{
		name:       name,
		workers:    workers,
		capacity:   capacity,
		jobTimeout: jobTimeout,
		jobs:       make(chan Job, capacity),
		logger:     logger,
	}
}

// Start launches the worker goroutines. Safe to call once.
func (p *Pool) Start() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.started || p.closed {
		return
	}
	p.started = true
	for i := range p.workers {
		p.wg.Add(1)
		go p.workerLoop(i + 1)
	}
}

// Enqueue submits a job without blocking. Returns false if the queue is full or closed.
func (p *Pool) Enqueue(job Job) bool {
	if job.Run == nil {
		return false
	}

	p.mu.RLock()
	if p.closed {
		p.mu.RUnlock()
		p.dropped.Add(1)
		return false
	}
	select {
	case p.jobs <- job:
		p.mu.RUnlock()
		p.enqueued.Add(1)
		return true
	default:
		p.mu.RUnlock()
		p.dropped.Add(1)
		if p.logger != nil {
			p.logger.Warn("background queue full, dropping job", "pool", p.name, "job", job.Name, "capacity", p.capacity)
		}
		return false
	}
}

// Shutdown closes the queue and waits for queued jobs to drain up to ctx deadline.
func (p *Pool) Shutdown(ctx context.Context) error {
	p.mu.Lock()
	if !p.closed {
		p.closed = true
		close(p.jobs)
	}
	p.mu.Unlock()

	done := make(chan struct{})
	go func() {
		p.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (p *Pool) Stats() Stats {
	return Stats{
		Workers:    p.workers,
		Capacity:   p.capacity,
		QueueDepth: len(p.jobs),
		Enqueued:   p.enqueued.Load(),
		Processed:  p.processed.Load(),
		Dropped:    p.dropped.Load(),
		Panics:     p.panics.Load(),
	}
}

func (p *Pool) workerLoop(workerID int) {
	defer p.wg.Done()
	for job := range p.jobs {
		p.executeJob(workerID, job)
	}
}

func (p *Pool) executeJob(workerID int, job Job) {
	ctx, cancel := context.WithTimeout(context.Background(), p.jobTimeout)
	defer cancel()

	defer func() {
		if rec := recover(); rec != nil {
			p.panics.Add(1)
			if p.logger != nil {
				p.logger.Error("background job panicked", "pool", p.name, "worker", workerID, "job", job.Name, "panic", rec)
			}
		}
		p.processed.Add(1)
	}()

	job.Run(ctx)
}
