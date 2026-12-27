package action

import (
	"context"

	"golang.org/x/sync/errgroup"
)

// BulkParallel is how many rows an action on several rows works on at once.
const BulkParallel = 4

// Bulk calls do for each of n rows, BulkParallel at a time, and returns the error of each row by index. An error does not stop the other rows.
func Bulk(ctx context.Context, n int, do func(ctx context.Context, i int) error) []error {
	errs := make([]error, n)
	var group errgroup.Group
	group.SetLimit(BulkParallel)
	for i := range n {
		group.Go(func() error {
			errs[i] = do(ctx, i)
			return nil
		})
	}
	// Every row keeps its own error in errs; the group has none to add.
	_ = group.Wait()
	return errs
}
