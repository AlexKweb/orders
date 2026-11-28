package workerpool

import (
	"context"
	"errors"
	"strconv"
	"sync"
)

func Run(ctx context.Context, n int, jobs []func(context.Context) error) error {
	wg := sync.WaitGroup{}
	errChan := make(chan error, len(jobs))
	commonErr := errors.Join(nil)
	jobChan := make(chan func(context.Context) error, n)
	for range n {
		wg.Add(1)
		go worker(ctx, &wg, jobChan, errChan)
	}
Loop:
	for i := range jobs {
		if ctx.Err() != nil {
			commonErr = errors.New("Jobs stopped at " + strconv.Itoa(i))
			break Loop
		}
		select {
		case <-ctx.Done():
			commonErr = errors.New("Jobs stopped at " + strconv.Itoa(i))
			break Loop
		case jobChan <- jobs[i]:
		}
	}
	close(jobChan)
	wg.Wait()
	close(errChan)
	for err := range errChan {
		commonErr = errors.Join(commonErr, err)
	}
	return errors.Join(commonErr, ctx.Err())
}

func worker(ctx context.Context, wg *sync.WaitGroup, jobChan <-chan func(context.Context) error, ErrChan chan<- error) {
	defer wg.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case job, ok := <-jobChan:
			if !ok {
				return
			}
			if ctx.Err() != nil {
				return
			}
			err := job(ctx)
			if err != nil {
				ErrChan <- err
			}
		}
	}
}
