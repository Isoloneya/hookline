// Package page содержит параметры пагинации списков.
package page

import (
	"net/url"
	"strconv"
)

const (
	DefaultSize = 20
	MaxSize     = 100
)

type Params struct {
	Page int
	Size int
}

func (p Params) Offset() int {
	return (p.Page - 1) * p.Size
}

// Parse читает page и page_size из строки запроса и приводит их к допустимым границам.
func Parse(query url.Values) Params {
	params := Params{Page: 1, Size: DefaultSize}
	if value, err := strconv.Atoi(query.Get("page")); err == nil && value > 0 {
		params.Page = value
	}
	if value, err := strconv.Atoi(query.Get("page_size")); err == nil && value > 0 {
		params.Size = min(value, MaxSize)
	}
	return params
}
