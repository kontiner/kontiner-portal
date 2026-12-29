package api

import (
	"net/http"
	"strconv"
)

// pageSize is how many rows one answer holds.
const pageSize = 50

// Page says which part of a list an answer holds.
type Page struct {
	Total int `json:"total"`
	// Page is from 1. It is the last one when the one asked for is after it.
	Page     int `json:"page"`
	PageSize int `json:"pageSize"`
}

// pageOf reads ?page=N, from 1. It answers the request itself when that is
// not a page.
func pageOf(w http.ResponseWriter, r *http.Request) (page int, ok bool) {
	v := r.URL.Query().Get("page")
	if v == "" {
		return 1, true
	}
	page, err := strconv.Atoi(v)
	if err != nil || page < 1 {
		writeError(w, http.StatusBadRequest, "invalid", "page must be a number from 1.")
		return 0, false
	}
	return page, true
}

// cut returns the rows of a page of all.
func cut[T any](all []T, page int) ([]T, Page) {
	p := Page{Total: len(all), Page: min(page, max(1, (len(all)+pageSize-1)/pageSize)), PageSize: pageSize}
	from := (p.Page - 1) * pageSize
	return all[from:min(from+pageSize, len(all))], p
}
