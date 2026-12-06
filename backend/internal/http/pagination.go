package httpapi

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/TopMDHealth/topmd-crm/backend/internal/service"
)

type pageQueryParams struct {
	Limit    int
	HasLimit bool
	Offset   int
}

// parsePageQuery extracts optional ?limit= and ?offset= parameters from the request URL.
func parsePageQuery(r *http.Request) (pageQueryParams, error) {
	var out pageQueryParams

	if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
		v, err := strconv.Atoi(rawLimit)
		if err != nil {
			return pageQueryParams{}, fmt.Errorf("%w: invalid limit", service.ErrBadRequest)
		}
		out.Limit = v
		out.HasLimit = true
	}

	if rawOffset := strings.TrimSpace(r.URL.Query().Get("offset")); rawOffset != "" {
		v, err := strconv.Atoi(rawOffset)
		if err != nil {
			return pageQueryParams{}, fmt.Errorf("%w: invalid offset", service.ErrBadRequest)
		}
		out.Offset = v
	}

	return out, nil
}
