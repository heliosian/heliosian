package parallel

import (
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
)

type Result[S, T any] struct {
	Input S
	Value T
	Err   error
}

// Something from outside can panic the code that reads it. Off a request's own goroutine that ends the server for every
// app, and does again at every start, so it fails that one read instead.
func Caught(read func() error) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic: %v", p)
			slog.Error("caught a panic", "panic", p, "stack", string(debug.Stack()))
		}
	}()
	return read()
}

func Alone(do func()) {
	_ = Caught(func() error {
		do()
		return nil
	})
}

func Read[T any](from func() (T, error)) (out T, err error) {
	err = Caught(func() (err error) {
		out, err = from()
		return err
	})
	return out, err
}

func Run[S, T any](inputs []S, workers int, f func(S) (T, error)) []Result[S, T] {
	results := make([]Result[S, T], len(inputs))
	next := make(chan *Result[S, T])
	var wg sync.WaitGroup
	for range min(len(inputs), workers) {
		wg.Go(func() {
			for result := range next {
				result.Value, result.Err = Read(func() (T, error) { return f(result.Input) })
			}
		})
	}
	for i, input := range inputs {
		results[i].Input = input
		next <- &results[i]
	}
	close(next)
	wg.Wait()
	return results
}
