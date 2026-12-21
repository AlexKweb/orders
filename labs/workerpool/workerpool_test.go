package workerpool

import (
	"context"
	"errors"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

// 1 Лимит. Задачи считают, сколько их работает одновременно,
// и тест проверяет, что больше n не было.
func TestWorkerpoolLimite(t *testing.T) {
	const (
		n         = 10
		countJobs = 10000
	)
	activeJobs, finishedJobs := atomic.Int32{}, atomic.Int32{}

	jobs := make([]func(context.Context) error, countJobs)
	for i := range jobs {
		jobs[i] = func(ctx context.Context) error {
			now := activeJobs.Add(1)
			defer finishedJobs.Add(1)
			defer activeJobs.Add(-1)
			if now > int32(n) {
				t.Errorf("Expected max active jobs <= %d, got: %d", n, now)
			}
			time.Sleep(time.Millisecond)
			if activeJobs.Load() > int32(n) {
				t.Errorf("Expected max active jobs <= %d, got: %d", n, now)
			}
			return nil
		}
	}

	parentCtx, cancelCtx := context.WithCancel(context.Background())
	defer cancelCtx()

	err := Run(parentCtx, n, jobs)
	if err != nil {
		t.Errorf("Error banchmark, got: %v", err)
	}
	if finishedJobs.Load() != countJobs {
		t.Errorf("Expected finished jobs == %d, got: %d", countJobs, finishedJobs.Load())
	}

}

// 2 Отмена. Отменяем контекст посреди работы и проверяем,
// что Run вернул context.Canceled и не запустил оставшиеся задачи.
func TestWorkerpoolCancelContext(t *testing.T) {
	const (
		n         = 10
		countJobs = 100
	)
	parentCtx, cancelCtx := context.WithCancel(context.Background())

	finishedJobs := atomic.Int32{}
	workChan := make(chan struct{})
	startCh := make(chan struct{}, countJobs)

	jobs := make([]func(context.Context) error, countJobs)
	for i := range jobs {
		jobs[i] = func(context.Context) error {
			defer finishedJobs.Add(1)
			startCh <- struct{}{}
			<-workChan
			return nil
		}
	}
	err := make(chan error)
	go func() {
		err <- Run(parentCtx, n, jobs)
	}()
	for i := 0; i < n; i++ {
		<-startCh
	}
	cancelCtx()
	close(workChan)

	errRun := <-err
	t.Logf("Finished jobs: %d", finishedJobs.Load())
	if !errors.Is(errRun, context.Canceled) {
		t.Errorf("Expected context.Canceled error, got: %v", errRun)
	}
	if finishedJobs.Load() != n {
		t.Errorf("Expected finished jobs == %d, got: %d", n, finishedJobs.Load())
	}
}

// 3 И один бенчмарк: задача, которая ждёт 1 мс (`time.Sleep`),
// прогон при n = 1, 4, 16 и 64.
func BenchmarkWorkerpoolRun(b *testing.B) {
	const jobsCount = 1000

	jobs := make([]func(context.Context) error, jobsCount)
	for i := range jobs {
		jobs[i] = func(context.Context) error {
			time.Sleep(time.Millisecond)
			return nil
		}
	}

	for n := 1; n <= 64; n *= 4 {

		b.Run("n="+strconv.Itoa(n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				err := Run(context.Background(), n, jobs)
				if err != nil {
					b.Fatalf("Error banchmark, got: %v", err)
				}
			}
		})
	}
}
