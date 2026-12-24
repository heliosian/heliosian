package db

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

func TestADocumentIsReadAgainOnlyWhenAskingAgainMayAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		in := &inbox{wake: newWake()}
		reads := []string{}
		answers := map[string][]error{"busy": {fmt.Errorf("%w: overloaded", errAskAgain), nil}, "broken": {errors.New("not mail")}, "fine": {nil}}
		pending := func() []string {
			out := []string{}
			for _, id := range []string{"busy", "broken", "fine"} {
				if len(answers[id]) > 0 || id == "broken" {
					out = append(out, id)
				}
			}
			return out
		}
		go in.readDocuments("test", pending, func(id string) error {
			reads = append(reads, id)
			err := answers[id][0]
			answers[id] = answers[id][1:]
			return err
		})
		in.wake.poke()
		time.Sleep(3 * askBackoff)
		in.wake.poke()
		synctest.Wait()
		if want := []string{"busy", "broken", "fine", "busy"}; !slices.Equal(reads, want) {
			t.Errorf("read %v, want %v", reads, want)
		}
		close(in.wake)
	})
}
