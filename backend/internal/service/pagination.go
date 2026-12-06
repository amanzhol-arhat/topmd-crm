package service

import "fmt"

const (
	// DefaultPageLimit is the default page size for paginated list endpoints.
	DefaultPageLimit = 50
	// MaxPageLimit is the maximum allowed page size per request.
	MaxPageLimit = 200
)

// PageMeta describes pagination state returned alongside list items.
type PageMeta struct {
	Limit   int  `json:"limit"`
	Offset  int  `json:"offset"`
	Total   int  `json:"total"`
	HasMore bool `json:"has_more"`
}

// NormalizePageParams validates and normalizes limit/offset.
// When hasLimit is false, DefaultPageLimit is used.
func NormalizePageParams(limit, offset int, hasLimit bool) (int, int, error) {
	if !hasLimit {
		limit = DefaultPageLimit
	} else if limit < 1 || limit > MaxPageLimit {
		return 0, 0, fmt.Errorf("%w: limit must be between 1 and %d", ErrBadRequest, MaxPageLimit)
	}
	if offset < 0 {
		return 0, 0, fmt.Errorf("%w: offset must be >= 0", ErrBadRequest)
	}
	return limit, offset, nil
}

// BuildPageMeta constructs PageMeta for a list response.
func BuildPageMeta(limit, offset, total, returned int) PageMeta {
	if total < 0 {
		total = 0
	}
	return PageMeta{
		Limit:   limit,
		Offset:  offset,
		Total:   total,
		HasMore: offset+returned < total,
	}
}

// MultiOrgFetchLimit returns the per-org row cap (offset + limit) needed when merging across organizations.
func MultiOrgFetchLimit(limit, offset int) int32 {
	const maxInt32 = 1<<31 - 1
	sum := int64(limit) + int64(offset)
	if sum <= 0 {
		return int32(DefaultPageLimit)
	}
	if sum > maxInt32 {
		return maxInt32
	}
	return int32(sum)
}
