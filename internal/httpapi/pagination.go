package httpapi

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"gorm.io/gorm"
)

const (
	defaultPage     = 1
	defaultPageSize = 20
	maxPageSize     = 100
)

type paginationParams struct {
	Page     int
	PageSize int
}

type paginatedResponse[T any] struct {
	Items    []T   `json:"items"`
	Total    int64 `json:"total"`
	Page     int   `json:"page"`
	PageSize int   `json:"page_size"`
}

func parsePagination(r *http.Request) (paginationParams, error) {
	query := r.URL.Query()
	page, err := paginationValue(query, "page", defaultPage, 0)
	if err != nil {
		return paginationParams{}, err
	}
	pageSize, err := paginationValue(query, "page_size", defaultPageSize, maxPageSize)
	if err != nil {
		return paginationParams{}, err
	}
	return paginationParams{Page: page, PageSize: pageSize}, nil
}

func paginationValue(query url.Values, key string, fallback, max int) (int, error) {
	values, exists := query[key]
	if !exists {
		return fallback, nil
	}
	if len(values) != 1 || values[0] == "" {
		return 0, fmt.Errorf("invalid %s", key)
	}
	value, err := strconv.Atoi(values[0])
	if err != nil || value < 1 {
		return 0, fmt.Errorf("invalid %s", key)
	}
	if max > 0 && value > max {
		return 0, fmt.Errorf("%s must not exceed %d", key, max)
	}
	return value, nil
}

func paginate[T any](query *gorm.DB, params paginationParams) (paginatedResponse[T], error) {
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return paginatedResponse[T]{}, err
	}
	page := params.Page
	if total == 0 {
		page = 1
	} else {
		lastPage := int((total + int64(params.PageSize) - 1) / int64(params.PageSize))
		if page > lastPage {
			page = lastPage
		}
	}
	offset := (page - 1) * params.PageSize
	items := make([]T, 0, params.PageSize)
	if err := query.Order("id DESC").Limit(params.PageSize).Offset(offset).Find(&items).Error; err != nil {
		return paginatedResponse[T]{}, err
	}
	return paginatedResponse[T]{
		Items:    items,
		Total:    total,
		Page:     page,
		PageSize: params.PageSize,
	}, nil
}
