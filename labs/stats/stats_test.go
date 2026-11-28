package stats

import (
	"sync"
	"testing"
)

func TestStats(t *testing.T) {
	const (
		n              = 1000
		statisticsOk   = "ok"
		statisticsFail = "fail"
	)
	s := New()
	var wg sync.WaitGroup
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.Record(statisticsOk)
			s.Record(statisticsFail)
		}()
	}

	wg.Wait()

	if got, want := s.Total(), int64(2)*n; got != want {
		t.Errorf("Total() = %d, want %d", got, want)
	}
	if got := s.ByStatus(statisticsOk); got != n {
		t.Errorf("ByStatus(%q) = %d, want %d", statisticsOk, got, n)
	}
	if got := s.ByStatus(statisticsFail); got != n {
		t.Errorf("ByStatus(%q) = %d, want %d", statisticsFail, got, n)
	}
	if got := s.ByStatus("unknown"); got != 0 {
		t.Errorf("ByStatus(unknown) = %d, want 0", got)
	}
}
