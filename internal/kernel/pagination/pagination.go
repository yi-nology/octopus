package pagination

type Page struct {
	Page int
	Size int
}

const maxPage = 1_000_000

func New(page, size int) Page {
	if page < 1 {
		page = 1
	}
	if page > maxPage {
		page = maxPage // 防 (page-1)*size 溢出为负 offset
	}
	if size < 1 {
		size = 20
	}
	if size > 200 {
		size = 200
	}
	return Page{Page: page, Size: size}
}

func (p Page) Offset() int { return (p.Page - 1) * p.Size }

type Result[T any] struct {
	Items      []T  `json:"items"`
	Pagination Meta `json:"pagination"`
}

type Meta struct {
	Page     int   `json:"page"`
	PageSize int   `json:"page_size"`
	Total    int64 `json:"total"`
}
