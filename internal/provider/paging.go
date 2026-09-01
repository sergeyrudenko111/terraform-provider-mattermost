package provider

import (
	"context"
	"fmt"
)

const (
	// perPage is the page size used when walking a paged listing. Mattermost
	// caps most collection endpoints at 200 items per page.
	perPage = 200
	// maxPages bounds a walk, so that an endpoint that never reports a short
	// page cannot hold a plan open indefinitely.
	maxPages = 500
)

// errTooManyPages reports a listing that exceeded the page budget.
var errTooManyPages = fmt.Errorf("more than %d pages of results", maxPages)

// listAll walks every page of a paged listing and returns the union.
//
// Mattermost signals the end of a collection with a short page rather than
// with a count or a cursor, so the walk stops when a page comes back smaller
// than the one that was asked for.
func listAll[T any](
	ctx context.Context,
	fetch func(ctx context.Context, page, perPage int) ([]T, error),
) ([]T, error) {
	var all []T

	for page := range maxPages {
		items, err := fetch(ctx, page, perPage)
		if err != nil {
			return nil, err
		}

		all = append(all, items...)

		if len(items) < perPage {
			return all, nil
		}
	}

	return all, errTooManyPages
}
